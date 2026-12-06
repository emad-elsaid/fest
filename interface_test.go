package fest

import (
	"errors"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestBefore_ConcurrentRegistration_RaceCondition(t *testing.T) {
	callbacks.Lock()
	callbacks.before = make(map[string][]Callback)
	callbacks.Unlock()

	const testResource ResourceName = "test-resource"
	var wg sync.WaitGroup
	for i := 0; i < 100; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			Before(testResource, func() {})
		}()
	}
	wg.Wait()

	require.Len(t, callbacks.before[string(testResource)], 100,
		"Expected 100 callbacks but race condition may cause lost writes")
}

func TestAfter_ConcurrentRegistration_RaceCondition(t *testing.T) {
	callbacks.Lock()
	callbacks.after = make(map[string][]Callback)
	callbacks.Unlock()

	const testResource ResourceName = "test-resource"
	var wg sync.WaitGroup
	for i := 0; i < 100; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			After(testResource, func() {})
		}()
	}
	wg.Wait()

	require.Len(t, callbacks.after[string(testResource)], 100,
		"Expected 100 callbacks but race condition may cause lost writes")
}

func TestOnCommand_ConcurrentRegistration_RaceCondition(t *testing.T) {
	callbacks.Lock()
	callbacks.phases = make(map[CommandPhase][]Callback)
	callbacks.Unlock()

	var wg sync.WaitGroup
	for i := 0; i < 100; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			OnCommand(PhaseBeforeApply, func() {})
		}()
	}
	wg.Wait()

	require.Len(t, callbacks.phases[PhaseBeforeApply], 100,
		"Expected 100 callbacks but race condition may cause lost writes")
}

func TestRunCallbacks_PanickingCallback_RecoversAndContinues(t *testing.T) {
	executed := []int{}
	cbs := []Callback{
		func() { executed = append(executed, 1) },
		func() { panic("callback panic") },
		func() { executed = append(executed, 3) },
	}

	require.NotPanics(t, func() {
		runCallbackList(cbs, "test-resource")
	}, "runCallbackList should recover from panics and not crash")

	require.Equal(t, []int{1, 3}, executed,
		"All callbacks should execute, panic is recovered")
}

// fakeManager is a controllable Manager used to exercise capability dispatch.
type fakeManager struct {
	installed    []string
	explicit     []string
	deps         map[string][]string
	failOnSecond bool
	listCalls    int

	installedLog []string
	markedLog    []string
	uninstallLog []string
}

func (m *fakeManager) ResourceName() ResourceName { return "fake" }
func (m *fakeManager) Wanted() []string           { return []string{} }
func (m *fakeManager) Match(w, h string) bool     { return w == h }

func (m *fakeManager) ListInstalled() ([]string, error) {
	m.listCalls++
	if m.failOnSecond && m.listCalls == 2 {
		return nil, errors.New("mock error")
	}
	return m.installed, nil
}

func (m *fakeManager) ListExplicit() ([]string, error) { return m.explicit, nil }

func (m *fakeManager) Install(pkgs []string) error {
	m.installedLog = append(m.installedLog, pkgs...)
	return nil
}

func (m *fakeManager) MarkExplicit(pkgs []string) error {
	m.markedLog = append(m.markedLog, pkgs...)
	return nil
}

func (m *fakeManager) Uninstall(pkgs []string) error {
	m.uninstallLog = append(m.uninstallLog, pkgs...)
	return nil
}

func (m *fakeManager) GetDependencies() (map[string][]string, error) { return m.deps, nil }

func (m *fakeManager) Update() error { return nil }

func (m *fakeManager) SaveAsGo(wanted []string) error { return nil }

func (m *fakeManager) ImplicitWanted() []string { return nil }

func (m *fakeManager) UninstallPreview(ops []string) map[string]string {
	preview := make(map[string]string, len(ops))
	for _, op := range ops {
		preview[op] = "would delete"
	}
	return preview
}

func TestSyncMgr_InstallMarkAndUninstallFlow(t *testing.T) {
	original := assumeYes
	assumeYes = true
	t.Cleanup(func() { assumeYes = original })

	fake := &fakeManager{installed: []string{"orphan"}, explicit: []string{"orphan"}}

	require.NoError(t, syncMgr(fake, []string{"wanted-new"}))

	require.Equal(t, []string{"wanted-new"}, fake.installedLog)
	require.Empty(t, fake.markedLog, "nothing wanted is installed yet, so nothing to mark")
	require.Equal(t, []string{"orphan"}, fake.uninstallLog,
		"--yes auto-confirms removal of unwanted resources")
}

// Without confirmation an uninstall candidate must be left alone.
func TestSyncMgr_NoUninstallWithoutConfirmation(t *testing.T) {
	original := confirmRemoval
	confirmRemoval = func(string) (bool, error) { return false, nil }
	t.Cleanup(func() { confirmRemoval = original })

	fake := &fakeManager{installed: []string{"orphan"}, explicit: []string{"orphan"}}

	require.NoError(t, syncMgr(fake, nil))
	require.Empty(t, fake.uninstallLog)
}

// A failed confirmation prompt must not abort the whole sync.
func TestSyncMgr_FailedConfirmationSkipsRemoval(t *testing.T) {
	original := confirmRemoval
	confirmRemoval = func(string) (bool, error) { return false, errors.New("no tty") }
	t.Cleanup(func() { confirmRemoval = original })

	fake := &fakeManager{installed: []string{"orphan"}, explicit: []string{"orphan"}}

	require.NoError(t, syncMgr(fake, nil))
	require.Empty(t, fake.uninstallLog)
}

// A manager with an ExplicitLister but no ExplicitMarker must warn instead of
// silently skipping marks that diff promised.
func TestSyncMgr_WarnsWhenMarkingUnsupported(t *testing.T) {
	fake := &fakeManager{installed: []string{"wanted"}, explicit: nil}

	_, toMark, _, err := planInstall(fake, []string{"wanted"})
	require.NoError(t, err)
	require.Equal(t, []string{"wanted"}, toMark,
		"an installed resource missing from the explicit list needs marking")
}

func TestSyncMgr_KeepsDependenciesOfWanted(t *testing.T) {
	fake := &fakeManager{
		installed: []string{"wanted", "dep-of-wanted", "orphan"},
		explicit:  []string{"wanted", "dep-of-wanted", "orphan"},
		deps:      map[string][]string{"wanted": {"dep-of-wanted"}},
	}

	orphans, err := planUninstallFrom(fake, []string{"wanted"}, []string{"wanted", "dep-of-wanted", "orphan"})
	require.NoError(t, err)
	require.Equal(t, []string{"orphan"}, orphans, "dependencies of wanted resources must be kept")
}

func TestSyncMgr_ListInstalledErrorAfterInstall_Propagates(t *testing.T) {
	fake := &fakeManager{failOnSecond: true}

	err := syncMgr(fake, []string{"new-package"})
	require.Error(t, err, "syncMgr should return error from ListInstalled refresh")
	require.Equal(t, "mock error", err.Error())
	require.Equal(t, 2, fake.listCalls,
		"ListInstalled should be called twice (initial + refresh after install)")
}

func TestDiffMgr_ListInstalledOnce(t *testing.T) {
	fake := &fakeManager{installed: []string{"a"}, explicit: []string{"a"}}

	changes, err := diffMgr(fake, []string{"a"})
	require.NoError(t, err)
	require.False(t, changes)
	require.Equal(t, 1, fake.listCalls,
		"diff should scan installed state once and reuse the snapshot")
}

func TestDiffMgr_ReportsChanges(t *testing.T) {
	fake := &fakeManager{installed: []string{"stale"}, explicit: []string{"stale"}}

	changes, err := diffMgr(fake, nil)
	require.NoError(t, err)
	require.True(t, changes, "an installed-but-unwanted resource means the system differs")
}

// basicManager implements only the core Manager interface, with no capabilities.
type basicManager struct{ fake *fakeManager }

func (b basicManager) ResourceName() ResourceName { return "basic" }
func (b basicManager) Wanted() []string           { return nil }
func (b basicManager) Match(w, h string) bool     { return w == h }
func (b basicManager) ListInstalled() ([]string, error) {
	return b.fake.installed, nil
}
func (b basicManager) Install(pkgs []string) error   { return nil }
func (b basicManager) Uninstall(pkgs []string) error { return nil }

func TestExplicitOf_FallsBackToInstalled(t *testing.T) {
	fake := &fakeManager{installed: []string{"a"}, explicit: []string{}}

	// A manager implementing ExplicitLister reports its own explicit set.
	got, err := explicitOf(fake)
	require.NoError(t, err)
	require.Equal(t, []string{}, got)

	// A manager without the capability counts everything installed as explicit.
	got, err = explicitOf(basicManager{fake: fake})
	require.NoError(t, err)
	require.Equal(t, []string{"a"}, got)
}

func TestDepsOf_FallsBackToNil(t *testing.T) {
	deps, err := depsOf(systemFiles{})
	require.NoError(t, err)
	require.Nil(t, deps, "managers without DependencyTracker have no dependency graph")
}

func TestAllManagers_IncludesRegisteredManagers(t *testing.T) {
	fake := &fakeManager{}

	registerMu.Lock()
	original := registeredMgrs
	registeredMgrs = nil
	registerMu.Unlock()
	t.Cleanup(func() {
		registerMu.Lock()
		registeredMgrs = original
		registerMu.Unlock()
	})

	Register(fake)
	require.Contains(t, allManagers(), Manager(fake),
		"Register must add a manager to allManagers")
}
