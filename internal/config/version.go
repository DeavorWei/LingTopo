package config

// AppVersion is the single source of truth for LingTopo application version.
const AppVersion = "v2.0.0"

// Database schema versions tracked via SQLite PRAGMA user_version.
const (
	GlobalSchemaVersion  = 4
	ProjectSchemaVersion = 11
)
