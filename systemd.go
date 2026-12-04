package fest

import (
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"github.com/emad-elsaid/types"
	"github.com/samber/lo"
)

const (
	ResourceSystemServices ResourceName = "System services"
	ResourceSystemTimers   ResourceName = "System timers"
	ResourceSystemSockets  ResourceName = "System sockets"
	ResourceUserServices   ResourceName = "User services"
	ResourceUserTimers     ResourceName = "User timers"
	ResourceUserSockets    ResourceName = "User sockets"
)

var (
	systemServices []string
	systemTimers   []string
	systemSockets  []string
	services       []string
	timers         []string
	sockets        []string
)

// SystemService declares system-level systemd services to enable.
// Services are enabled and started on apply.
//
// Example:
//
//	fest.SystemService("docker", "sshd")
func SystemService(svcs ...string) { addUnique(&systemServices, svcs...) }

// SystemTimer declares system-level systemd timers to enable.
//
// Example:
//
//	fest.SystemTimer("fstrim")
func SystemTimer(tmrs ...string) { addUnique(&systemTimers, tmrs...) }

// SystemSocket declares system-level systemd sockets to enable.
//
// Example:
//
//	fest.SystemSocket("docker")
func SystemSocket(socks ...string) { addUnique(&systemSockets, socks...) }

// Service declares user-level systemd services to enable.
// Services run as the current user.
//
// Example:
//
//	fest.Service("syncthing", "ssh-agent")
func Service(svcs ...string) { addUnique(&services, svcs...) }

// Timer declares user-level systemd timers to enable.
//
// Example:
//
//	fest.Timer("backup")
func Timer(tmrs ...string) { addUnique(&timers, tmrs...) }

// Socket declares user-level systemd sockets to enable.
//
// Example:
//
//	fest.Socket("pipewire")
func Socket(socks ...string) { addUnique(&sockets, socks...) }

type systemdManager struct {
	resource     ResourceName
	unitType     string
	user         bool
	wanted       *[]string
	funcName     string
	filename     string
	socketWanted *[]string
}

func (s systemdManager) ResourceName() string         { return string(s.resource) }
func (s systemdManager) Wanted() []string             { return *s.wanted }
func (s systemdManager) Match(want, have string) bool { return want == have }

func (s *systemdManager) ListInstalled() ([]string, error) {
	return listSystemdUnits(s.unitType, s.user)
}

func (s *systemdManager) ListExplicit() ([]string, error) { return s.ListInstalled() }

// invalidate clears the shared unit list after a mutation.
func (s *systemdManager) invalidate() {
	systemdUnitCaches[s.user].invalidate()
}

func (s *systemdManager) Install(units []string) error {
	defer s.invalidate()

	var args []string
	if s.user {
		args = append(args, "--user")
	}

	args = append(args, "enable", "--now")
	for _, unit := range units {
		args = append(args, unit+"."+s.unitType)
	}

	if s.user {
		return types.Cmd("systemctl", args...).Interactive().Error()
	}

	return types.Sudo("systemctl", args...).Interactive().Error()
}

func (s *systemdManager) Uninstall(units []string) error {
	defer s.invalidate()

	var args []string
	if s.user {
		args = append(args, "--user")
	}

	args = append(args, "disable", "--now")
	for _, unit := range units {
		args = append(args, unit+"."+s.unitType)
	}

	if s.user {
		return types.Cmd("systemctl", args...).Interactive().Error()
	}

	return types.Sudo("systemctl", args...).Interactive().Error()
}

func (s *systemdManager) MarkExplicit([]string) error                   { return nil }
func (s *systemdManager) Update() error                                 { return nil }
func (s *systemdManager) GetDependencies() (map[string][]string, error) { return nil, nil }

// ImplicitWanted returns service units that are already present because a
// declared socket activates them (socket activation). These are implicitly
// wanted: fest must not enable, disable, or persist them as a separate
// resource. Only meaningful for service managers; other unit types return nil.
func (s *systemdManager) ImplicitWanted() []string {
	if s.unitType != "service" || s.socketWanted == nil {
		return nil
	}
	return socketActivatedServices(*s.socketWanted, s.user)
}

func (s *systemdManager) SaveAsGo(wanted []string) error {
	installed, err := s.ListInstalled()
	if err != nil {
		return err
	}

	diff := lo.Without(installed, wanted...)
	diff = lo.Without(diff, s.ImplicitWanted()...)
	if len(diff) == 0 {
		logSuccess(s.ResourceName())
		return nil
	}

	if err := saveAsGoFile(s.filename, s.funcName, diff); err != nil {
		return err
	}
	logSuccess(s.ResourceName(), "file", s.filename, "count", len(diff))
	return nil
}

// socketActivatedServices returns the service units that are activated by the
// given sockets. Each socket triggers its same-name service by default, or an
// explicitly configured service via the socket's Service= option. These become
// implicitly present so fest does not manage them as separate resources.
func socketActivatedServices(sockets []string, user bool) []string {
	triggers := make(map[string][]string, len(sockets))
	for _, sock := range sockets {
		triggers[sock] = socketTriggerServices(sock, user)
	}
	return socketServicesByTriggers(sockets, triggers)
}

// socketTriggerServices returns the bare names of the services a socket
// activates according to systemd's Triggers property. Empty when the socket is
// unknown or does not trigger a service.
func socketTriggerServices(sock string, user bool) []string {
	args := []string{"show", sock + ".socket", "--property=Triggers", "--value"}
	if user {
		args = append([]string{"--user"}, args...)
	}
	stdout, err := types.Cmd("systemctl", args...).StdoutErr()
	if err != nil || strings.TrimSpace(stdout) == "" {
		return nil
	}
	return lo.FilterMap(strings.Fields(stdout), func(unit string, _ int) (string, bool) {
		unit = strings.TrimSuffix(unit, ".service")
		return unit, unit != ""
	})
}

// socketServicesByTriggers resolves the service activated by each socket using
// an explicit trigger map, falling back to the same-name service when a socket
// activates none.
func socketServicesByTriggers(sockets []string, triggers map[string][]string) []string {
	services := make([]string, 0, len(sockets))
	for _, sock := range sockets {
		next := triggers[sock]
		if len(next) == 0 {
			next = []string{sock}
		}
		services = append(services, next...)
	}
	return lo.Uniq(services)
}

// systemdUnitCache memoizes enabled unit files for one systemd scope.
type systemdUnitCache struct {
	mu     sync.Mutex
	user   bool
	units  map[string][]string
	cached bool
	err    error
}

// list returns the enabled units of the given type.
func (c *systemdUnitCache) list(unitType string) ([]string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if !c.cached {
		c.units, c.err = listEnabledUnits(c.user)
		c.cached = c.err == nil
	}
	if c.err != nil {
		return nil, c.err
	}

	return c.units[unitType], nil
}

// invalidate drops the cached result.
func (c *systemdUnitCache) invalidate() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.units = nil
	c.cached = false
	c.err = nil
}

var systemdUnitCaches = map[bool]*systemdUnitCache{
	false: {user: false},
	true:  {user: true},
}

// invalidateSystemdCaches drops cached unit lists for both scopes.
func invalidateSystemdCaches() {
	for _, cache := range systemdUnitCaches {
		cache.invalidate()
	}
}

// listSystemdUnits returns enabled systemd units of the given type.
// If user is true, lists user units; otherwise lists system units.
func listSystemdUnits(unitType string, user bool) ([]string, error) {
	return systemdUnitCaches[user].list(unitType)
}

// systemdUnitsFromSystemctl forces the systemctl source, used by tests.
var systemdUnitsFromSystemctl bool

// knownUnitTypes are the systemd unit types fest manages.
var knownUnitTypes = map[string]struct{}{
	"service": {},
	"socket":  {},
	"timer":   {},
}

// errNoUnitConfigDirs means no systemd config dir was found.
var errNoUnitConfigDirs = errors.New("no systemd config dirs found")

// listEnabledUnits lists enabled unit files for a scope, grouped by unit type.
func listEnabledUnits(user bool) (map[string][]string, error) {
	if !systemdUnitsFromSystemctl {
		units, err := enabledUnitsFromDisk(user)
		if err == nil {
			return units, nil
		}

		slog.Debug("Falling back to systemctl list-unit-files", "error", err)
	}
	return enabledUnitsFromSystemctl(user)
}

// enabledUnitsFromDisk reads systemd enablement symlinks directly.
func enabledUnitsFromDisk(user bool) (map[string][]string, error) {
	return enabledUnitsInDirs(unitConfigDirs(user), unitFilePathDirs(user))
}

// enabledUnitsInDirs collects enabled units from systemd config dirs.
func enabledUnitsInDirs(configDirs, unitDirs []string) (map[string][]string, error) {
	units := make(map[string][]string, 4)
	seen := make(map[string]struct{})

	add := func(base string) {
		name, unitType := splitUnitName(base)
		if _, ok := knownUnitTypes[unitType]; !ok {
			return
		}
		if unitMasked(configDirs, base) {
			return
		}

		key := unitType + "/" + name
		if _, ok := seen[key]; ok {
			return
		}
		seen[key] = struct{}{}
		units[unitType] = append(units[unitType], name)
	}

	// addWants treats a .wants/.requires link as enabling its target.
	addWants := func(link string) {
		info, err := os.Stat(link)
		if err != nil || info.IsDir() {
			return
		}
		target, err := os.Readlink(link)
		if err != nil {
			return
		}
		add(filepath.Base(target))
	}

	// addAlias treats a config-dir symlink as enabling a unit in a unit dir.
	addAlias := func(link string) {
		target, err := filepath.EvalSymlinks(link)
		if err != nil || !inDirs(target, unitDirs) {
			return
		}
		add(filepath.Base(target))
	}

	// scanWants records the symlinks inside one .wants/.requires dir.
	scanWants := func(dir string) {
		links, err := os.ReadDir(dir)
		if err != nil {
			return
		}
		for _, want := range links {
			if want.Type()&fs.ModeSymlink != 0 {
				addWants(filepath.Join(dir, want.Name()))
			}
		}
	}

	found := false
	for _, dir := range configDirs {
		entries, err := os.ReadDir(dir)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		found = true

		for _, entry := range entries {
			link := filepath.Join(dir, entry.Name())
			if entry.Type()&fs.ModeSymlink != 0 {
				if isWantsDir(entry.Name()) {
					scanWants(link)
				} else {
					addAlias(link)
				}
				continue
			}
			if entry.IsDir() && isWantsDir(entry.Name()) {
				scanWants(link)
			}
		}
	}

	if !found {
		return nil, errNoUnitConfigDirs
	}
	return units, nil
}

// unitMasked reports whether unit is masked in one of configDirs.
func unitMasked(configDirs []string, unit string) bool {
	for _, dir := range configDirs {
		path := filepath.Join(dir, unit)
		info, err := os.Lstat(path)
		if err != nil || info.Mode()&fs.ModeSymlink == 0 {
			continue
		}
		if target, err := filepath.EvalSymlinks(path); err == nil && target == "/dev/null" {
			return true
		}
	}
	return false
}

// enabledUnitsFromSystemctl asks systemctl which units are enabled.
func enabledUnitsFromSystemctl(user bool) (map[string][]string, error) {
	args := []string{"list-unit-files", "--state=enabled", "--no-legend"}
	if user {
		args = append([]string{"--user"}, args...)
	}

	stdout, err := types.Cmd("systemctl", args...).StdoutErr()
	if strings.TrimSpace(stdout) == "" {
		return map[string][]string{}, nil
	}
	if err != nil {
		return nil, err
	}

	units := make(map[string][]string, 4)
	for line := range strings.SplitSeq(strings.TrimSpace(stdout), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 || fields[1] == "static" {
			continue
		}

		name, unitType := splitUnitName(fields[0])
		if _, ok := knownUnitTypes[unitType]; !ok {
			continue
		}
		units[unitType] = append(units[unitType], name)
	}

	return units, nil
}

// unitConfigDirs returns the dirs where systemd enablement symlinks live.
func unitConfigDirs(user bool) []string {
	if !user {
		return []string{"/etc/systemd/system", "/run/systemd/system"}
	}

	var dirs []string
	if config, err := os.UserConfigDir(); err == nil {
		dirs = append(dirs, filepath.Join(config, "systemd", "user"))
	}

	if runtime := os.Getenv("XDG_RUNTIME_DIR"); runtime != "" {
		dirs = append(dirs, filepath.Join(runtime, "systemd", "user"))
	} else {
		dirs = append(dirs, filepath.Join("/run/user", strconv.Itoa(os.Getuid()), "systemd", "user"))
	}

	return append(dirs, "/etc/systemd/user")
}

// unitFilePathDirs returns the dirs that hold actual unit files.
func unitFilePathDirs(user bool) []string {
	dirs := unitConfigDirs(user)
	if user {
		return append(dirs, "/usr/local/lib/systemd/user", "/usr/lib/systemd/user")
	}
	return append(dirs, "/usr/local/lib/systemd/system", "/usr/lib/systemd/system", "/lib/systemd/system")
}

// isWantsDir reports whether name is a systemd .wants or .requires dir.
func isWantsDir(name string) bool {
	return strings.HasSuffix(name, ".wants") || strings.HasSuffix(name, ".requires")
}

// inDirs reports whether path lives directly in one of dirs.
func inDirs(path string, dirs []string) bool {
	return lo.Contains(dirs, filepath.Dir(path))
}

// splitUnitName splits "foo.service" into "foo" and "service".
func splitUnitName(unit string) (name, unitType string) {
	if dot := strings.LastIndexByte(unit, '.'); dot > 0 && dot < len(unit)-1 {
		return unit[:dot], unit[dot+1:]
	}
	return unit, ""
}
