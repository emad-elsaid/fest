package fest

// Resource names identify each manager's resource type in logs, callbacks and save files.
const (
	ResourcePackages       ResourceName = "Packages"
	ResourceNpmPackages    ResourceName = "NPM packages"
	ResourceGoPackages     ResourceName = "Go packages"
	ResourceRubyGems       ResourceName = "Ruby gems"
	ResourceFlatpak        ResourceName = "Flatpak"
	ResourceSystemServices ResourceName = "System services"
	ResourceSystemTimers   ResourceName = "System timers"
	ResourceSystemSockets  ResourceName = "System sockets"
	ResourceUserServices   ResourceName = "User services"
	ResourceUserTimers     ResourceName = "User timers"
	ResourceUserSockets    ResourceName = "User sockets"
	ResourceUserGroups     ResourceName = "User groups"
	ResourceSystemFiles    ResourceName = "System files"
	ResourceSystemConfig   ResourceName = "System config"
	ResourceBrokenSymlinks ResourceName = "Broken symlinks"
	ResourceSysctl         ResourceName = "Kernel parameters"
	ResourceHostname       ResourceName = "Hostname"
	ResourcePacmanIgnore   ResourceName = "Ignored packages"
)
