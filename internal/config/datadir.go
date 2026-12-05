package config

import (
	"flag"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
)

// IsLoopbackHost returns true if host binds exclusively to local loopback (localhost / 127.0.0.1 / ::1).
func IsLoopbackHost(host string) bool {
	h := strings.TrimSpace(host)
	if h == "" || strings.EqualFold(h, "localhost") {
		return true
	}
	h = strings.TrimPrefix(strings.TrimSuffix(h, "]"), "[")
	if ip := net.ParseIP(h); ip != nil {
		return ip.IsLoopback()
	}
	return false
}

const (
	// DefaultPort is the default HTTP listening port.
	DefaultPort = 31943
	// MaxPortConflicts is the maximum number of port conflicts tolerated during startup.
	MaxPortConflicts = 5
)

// AppConfig holds runtime configuration and unified ./lingTopoData paths.
type AppConfig struct {
	Host        string
	Port        int
	NoBrowser   bool
	LogMaxMB    int
	DataRoot    string
	LogsDir     string
	DBDir       string
	ProjectsDir string
	ExportsDir  string
	BackupsDir  string
	GlobalDB    string
}

// ParseFlags parses command line flags without terminating tests.
func ParseFlags(args []string) (*AppConfig, error) {
	fs := flag.NewFlagSet("lingtopo", flag.ContinueOnError)
	host := fs.String("host", "127.0.0.1", "HTTP listen host")
	port := fs.Int("port", DefaultPort, "HTTP listen port (0 for random free port; conflicts shift the port by +1)")
	noBrowser := fs.Bool("no-browser", false, "Do not open system default browser automatically")
	logMaxMB := fs.Int("log-max-mb", 10, "Maximum active log.log size in MB before size-based rotation")
	dataDir := fs.String("data-dir", "", "Custom path for lingTopoData directory")

	if err := fs.Parse(args); err != nil {
		return nil, err
	}

	root := *dataDir
	if root == "" {
		cwd, err := os.Getwd()
		if err != nil {
			exePath, exeErr := os.Executable()
			if exeErr != nil {
				return nil, fmt.Errorf("resolve working directory: %w", err)
			}
			cwd = filepath.Dir(exePath)
		}
		root = filepath.Join(cwd, "lingTopoData")
	}

	return InitDataDirs(root, *host, *port, *noBrowser, *logMaxMB)
}

// InitDataDirs ensures ./lingTopoData and all standard subdirectories exist.
func InitDataDirs(dataRoot string, host string, port int, noBrowser bool, logMaxMB int) (*AppConfig, error) {
	absRoot, err := filepath.Abs(dataRoot)
	if err != nil {
		return nil, fmt.Errorf("resolve data root abs path: %w", err)
	}
	if logMaxMB <= 0 {
		logMaxMB = 10
	}

	cfg := &AppConfig{
		Host:        host,
		Port:        port,
		NoBrowser:   noBrowser,
		LogMaxMB:    logMaxMB,
		DataRoot:    absRoot,
		LogsDir:     filepath.Join(absRoot, "logs"),
		DBDir:       filepath.Join(absRoot, "db"),
		ProjectsDir: filepath.Join(absRoot, "projects"),
		ExportsDir:  filepath.Join(absRoot, "exports"),
		BackupsDir:  filepath.Join(absRoot, "backups"),
		GlobalDB:    filepath.Join(absRoot, "db", "global.db"),
	}

	for _, dir := range []string{cfg.DataRoot, cfg.LogsDir, cfg.DBDir, cfg.ProjectsDir, cfg.ExportsDir, cfg.BackupsDir} {
		if err := os.MkdirAll(dir, 0755); err != nil {
			return nil, fmt.Errorf("create runtime directory %s: %w", dir, err)
		}
	}

	return cfg, nil
}
