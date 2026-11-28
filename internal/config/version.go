package config

// AppVersion is the single source of truth for LingTopo application version.
const AppVersion = "v1.3.0"

// Database schema versions tracked via SQLite PRAGMA user_version.
const (
	GlobalSchemaVersion  = 4
	ProjectSchemaVersion = 4
)
