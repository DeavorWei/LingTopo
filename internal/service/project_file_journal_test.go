package service

import (
	"bufio"
	"bytes"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"lingtopo/internal/config"
	"lingtopo/internal/database"
	"lingtopo/internal/model"
)

var journalStages = []string{"prepared", "live_removed", "live_installed", "registry_mutated", "commit_ready", "committed"}

type journalDiskFixture struct {
	cfg      *config.AppConfig
	global   *sql.DB
	manager  *database.ProjectDBManager
	projects *ProjectService
	backups  *BackupService
}

func openJournalDiskFixture(t *testing.T, root string) *journalDiskFixture {
	t.Helper()
	cfg, err := config.InitDataDirs(filepath.Join(root, "data"), "127.0.0.1", 0, true, 10)
	if err != nil {
		t.Fatal(err)
	}
	global, err := sql.Open("sqlite", filepath.Join(root, "global.db"))
	if err != nil {
		t.Fatal(err)
	}
	global.SetMaxOpenConns(1)
	mustSafetyExec(t, global, `PRAGMA foreign_keys=ON;PRAGMA journal_mode=WAL;PRAGMA synchronous=NORMAL;
 CREATE TABLE IF NOT EXISTS projects_registry(id TEXT PRIMARY KEY,name TEXT NOT NULL,db_filename TEXT NOT NULL UNIQUE,
 project_code TEXT NOT NULL DEFAULT '',customer TEXT NOT NULL DEFAULT '',author TEXT NOT NULL DEFAULT '',version TEXT NOT NULL DEFAULT 'v1.0',
 description TEXT NOT NULL DEFAULT '',last_opened_at TEXT NOT NULL DEFAULT '',created_at TEXT NOT NULL DEFAULT '',updated_at TEXT NOT NULL DEFAULT '');
 CREATE TABLE IF NOT EXISTS global_meta(key TEXT PRIMARY KEY,value TEXT NOT NULL);`)
	mgr := database.NewProjectDBManager(global, cfg.ProjectsDir)
	projects := NewProjectService(global, mgr, nil, cfg.ProjectsDir)
	backups := NewBackupService(global, mgr, cfg.BackupsDir)
	projects.SetBackupService(backups)
	t.Cleanup(func() { _ = mgr.CloseAll(); _ = global.Close() })
	return &journalDiskFixture{cfg, global, mgr, projects, backups}
}

func journalOperationRow(t *testing.T, f *journalDiskFixture) projectFileOperation {
	t.Helper()
	var op projectFileOperation
	if err := f.global.QueryRow("SELECT id,project_id,kind,state,live_path,evidence_dir,old_sha256,new_sha256 FROM project_file_operations").Scan(&op.id, &op.projectID, &op.kind, &op.state, &op.livePath, &op.evidenceDir, &op.oldHash, &op.newHash); err != nil {
		t.Fatal(err)
	}
	// The journal stores portable basenames, not paths relative to the test's
	// working directory. Check that contract before resolving filesystem paths.
	if op.livePath != filepath.Base(op.livePath) || op.evidenceDir != filepath.Base(op.evidenceDir) {
		t.Fatalf("journal persisted non-basename paths: live=%q evidence=%q", op.livePath, op.evidenceDir)
	}
	var err error
	op.livePath, err = resolveProjectJournalPath(f.cfg.ProjectsDir, op.livePath, false)
	if err != nil {
		t.Fatal(err)
	}
	op.evidenceDir, err = resolveProjectJournalPath(f.cfg.ProjectsDir, op.evidenceDir, true)
	if err != nil {
		t.Fatal(err)
	}
	return op
}

func executeJournalLifecycle(f *journalDiskFixture, method, sourceID, backupID, root string) error {
	switch method {
	case "create":
		_, err := f.projects.CreateProject(&model.ProjectRegistry{Name: "new"})
		return err
	case "clone":
		_, err := f.projects.CloneProject(sourceID, "new")
		return err
	case "import":
		_, err := f.projects.ImportProjectFile(filepath.Join(root, "import.ltopo"), "new", false)
		return err
	case "delete":
		return f.projects.DeleteProject(sourceID)
	case "restore":
		return f.backups.RestoreBackup(sourceID, backupID)
	}
	return fmt.Errorf("unknown lifecycle %s", method)
}

// The environment controls this test helper only; production has no crash flag.
// The helper pauses at the requested stage; its parent kills the process so
// neither a service return nor any Go defer can compensate before recovery.
func TestProjectFileJournalCrashProcess(t *testing.T) {
	root := os.Getenv("LINGTOPO_JOURNAL_TEST_ROOT")
	if root == "" {
		return
	}
	f := openJournalDiskFixture(t, root)
	stage := os.Getenv("LINGTOPO_JOURNAL_TEST_STAGE")
	hook := func(at string) error {
		if at == stage {
			fmt.Fprintln(os.Stdout, "JOURNAL_READY:"+at)
			<-time.After(time.Minute)
			os.Exit(74) // parent must kill us; never mistake this timeout for success
		}
		return nil
	}
	f.projects.fileOperationHook, f.backups.fileOperationHook = hook, hook
	err := executeJournalLifecycle(f, os.Getenv("LINGTOPO_JOURNAL_TEST_METHOD"), os.Getenv("LINGTOPO_JOURNAL_TEST_SOURCE"), os.Getenv("LINGTOPO_JOURNAL_TEST_BACKUP"), root)
	t.Fatalf("helper did not terminate at %s: %v", stage, err)
}

func crashJournalLifecycle(t *testing.T, root, method, stage, sourceID, backupID string) {
	t.Helper()
	cmd := exec.Command(os.Args[0], "-test.run=^TestProjectFileJournalCrashProcess$", "-test.v")
	cmd.Env = append(os.Environ(), "LINGTOPO_JOURNAL_TEST_ROOT="+root, "LINGTOPO_JOURNAL_TEST_METHOD="+method, "LINGTOPO_JOURNAL_TEST_STAGE="+stage, "LINGTOPO_JOURNAL_TEST_SOURCE="+sourceID, "LINGTOPO_JOURNAL_TEST_BACKUP="+backupID)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if cmd.ProcessState == nil {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
		}
	}()
	ready := make(chan string, 1)
	go func() {
		scanner := bufio.NewScanner(stdout)
		for scanner.Scan() {
			if strings.HasPrefix(scanner.Text(), "JOURNAL_READY:") {
				ready <- strings.TrimPrefix(scanner.Text(), "JOURNAL_READY:")
				return
			}
		}
		ready <- ""
	}()
	select {
	case at := <-ready:
		if at != stage {
			t.Fatalf("helper did not reach stage %s: %s", stage, stderr.String())
		}
	case <-time.After(10 * time.Second):
		t.Fatalf("helper did not reach stage %s before timeout", stage)
	}
	if err := cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	err = cmd.Wait()
	var exited *exec.ExitError
	if !errors.As(err, &exited) || exited.ExitCode() == 0 {
		t.Fatalf("expected forced child termination, got %v: %s", err, stderr.String())
	}
	t.Logf("actual child interrupted: method=%s stage=%s forced_kill=true exit=%d", method, stage, exited.ExitCode())
}

func prepareJournalLifecycle(t *testing.T, root, method string) (*journalDiskFixture, *model.ProjectRegistry, string) {
	t.Helper()
	f := openJournalDiskFixture(t, root)
	p, err := f.projects.CreateProject(&model.ProjectRegistry{Name: "old"})
	if err != nil {
		t.Fatal(err)
	}
	pdb, err := f.manager.GetProjectDB(p.ID)
	if err != nil {
		t.Fatal(err)
	}
	mustSafetyExec(t, pdb, "INSERT INTO project_devices(id,hostname,category,model) VALUES('old','old','Switch','test')")
	backupID := ""
	if method == "restore" {
		backup, err := f.backups.CreateBackup(p.ID, "original")
		if err != nil {
			t.Fatal(err)
		}
		backupID = backup.ID
		if _, err := f.projects.UpdateProject(p.ID, &model.ProjectRegistry{Name: "live"}); err != nil {
			t.Fatal(err)
		}
		mustSafetyExec(t, pdb, "INSERT INTO project_devices(id,hostname,category,model) VALUES('live','live','Switch','test')")
	}
	if method == "import" {
		if err := f.manager.SnapshotProject(p.ID, filepath.Join(root, "import.ltopo")); err != nil {
			t.Fatal(err)
		}
	}
	if err := f.manager.CloseAll(); err != nil {
		t.Fatal(err)
	}
	return f, p, backupID
}

func assertRecoveredLifecycle(t *testing.T, f *journalDiskFixture, op projectFileOperation, method string, committed bool) {
	t.Helper()
	if n := safetyCount(t, f.global, "SELECT COUNT(*) FROM project_file_operations"); n != 0 {
		t.Fatalf("recovery retained %d completed journal rows", n)
	}
	if _, err := os.Stat(op.evidenceDir); !os.IsNotExist(err) {
		t.Fatalf("completed evidence was not cleaned: %v", err)
	}
	wantAbsent := (!committed && op.kind == "register") || (committed && op.kind == "delete")
	if wantAbsent {
		if n := safetyCount(t, f.global, "SELECT COUNT(*) FROM projects_registry WHERE id=?", op.projectID); n != 0 {
			t.Fatal("absent decision retained registry")
		}
		if _, err := os.Stat(op.livePath); !os.IsNotExist(err) {
			t.Fatalf("absent decision retained live file: %v", err)
		}
		return
	}
	var registryName string
	if err := f.global.QueryRow("SELECT name FROM projects_registry WHERE id=?", op.projectID).Scan(&registryName); err != nil {
		t.Fatal(err)
	}
	db, err := database.OpenExistingSQLite(op.livePath, true)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	meta, err := readProjectMetaChecked(db)
	if err != nil {
		t.Fatal(err)
	}
	wantName := "old"
	if op.kind == "register" {
		wantName = "new"
	}
	if method == "restore" && !committed {
		wantName = "live"
	}
	if registryName != wantName || meta.Name != wantName {
		t.Fatalf("file/registry split: registry=%q meta=%q want=%q", registryName, meta.Name, wantName)
	}
	wantDevices := 1
	if method == "restore" && !committed {
		wantDevices = 2
	}
	if method == "create" {
		wantDevices = 0
	}
	if n := safetyCount(t, db, "SELECT COUNT(*) FROM project_devices"); n != wantDevices {
		t.Fatalf("wrong selected project contents: %d want %d", n, wantDevices)
	}
}

func TestProjectFileJournalActualLifecycleProcessInterruptions(t *testing.T) {
	for _, method := range []string{"create", "clone", "import", "delete", "restore"} {
		for _, stage := range journalStages {
			t.Run(method+"/"+stage, func(t *testing.T) {
				root := t.TempDir()
				f, p, backupID := prepareJournalLifecycle(t, root, method)
				crashJournalLifecycle(t, root, method, stage, p.ID, backupID)
				op := journalOperationRow(t, f)
				committed := stage == "committed"
				wantState := "prepared"
				if committed {
					wantState = "committed"
				}
				if op.state != wantState {
					t.Fatalf("decision not independently durable: got %q want %q", op.state, wantState)
				}
				// registry changes at registry_mutated/commit_ready must roll back with
				// the uncommitted journal transition when the child dies.
				var name string
				err := f.global.QueryRow("SELECT name FROM projects_registry WHERE id=?", op.projectID).Scan(&name)
				if op.kind == "register" && !committed && err != sql.ErrNoRows {
					t.Fatalf("uncommitted registry insert survived: name=%s err=%v", name, err)
				}
				if op.kind == "delete" && !committed && err != nil {
					t.Fatalf("uncommitted registry delete survived: %v", err)
				}
				if method == "restore" && name != map[bool]string{false: "live", true: "old"}[committed] {
					t.Fatalf("registry did not share decision: %q", name)
				}
				if _, err := f.manager.GetProjectDB(op.projectID); err == nil || !strings.Contains(err.Error(), filepath.Base(op.evidenceDir)) {
					t.Fatalf("pending operation was accessible or lost path: %v", err)
				}
				if err := f.projects.RecoverPendingProjectFileOperations(); err != nil {
					t.Fatal(err)
				}
				assertRecoveredLifecycle(t, f, op, method, committed)
				if err := f.projects.RecoverPendingProjectFileOperations(); err != nil {
					t.Fatalf("recovery not idempotent: %v", err)
				}
			})
		}
	}
}

func TestProjectFileJournalInjectedFailuresChooseDurableDecision(t *testing.T) {
	for _, method := range []string{"create", "clone", "import", "delete", "restore"} {
		for _, stage := range journalStages {
			t.Run(method+"/"+stage, func(t *testing.T) {
				root := t.TempDir()
				f, p, backupID := prepareJournalLifecycle(t, root, method)
				injected := errors.New("injected file phase failure")
				var captured projectFileOperation
				hook := func(at string) error {
					if at == "prepared" {
						captured = journalOperationRow(t, f)
					}
					if at == stage {
						return injected
					}
					return nil
				}
				f.projects.fileOperationHook, f.backups.fileOperationHook = hook, hook
				err := executeJournalLifecycle(f, method, p.ID, backupID, root)
				if !errors.Is(err, injected) {
					t.Fatalf("phase failure not returned: %v", err)
				}
				if err := f.projects.RecoverPendingProjectFileOperations(); err != nil {
					t.Fatal(err)
				}
				assertRecoveredLifecycle(t, f, captured, method, stage == "committed")
			})
		}
	}
}

func TestProjectFileJournalMissingEvidenceIsRetainedAndRetryable(t *testing.T) {
	for _, stage := range []string{"live_removed", "committed"} {
		t.Run(stage, func(t *testing.T) {
			root := t.TempDir()
			f, p, backupID := prepareJournalLifecycle(t, root, "restore")
			crashJournalLifecycle(t, root, "restore", stage, p.ID, backupID)
			op := journalOperationRow(t, f)
			wanted := filepath.Join(op.evidenceDir, "old.ltopo")
			if stage == "committed" {
				wanted = filepath.Join(op.evidenceDir, "new.ltopo")
			}
			saved := filepath.Join(root, "repair.ltopo")
			if err := copyFileAtomic(wanted, saved); err != nil {
				t.Fatal(err)
			}
			if err := os.Remove(wanted); err != nil {
				t.Fatal(err)
			}
			if err := os.Remove(op.livePath); err != nil && !os.IsNotExist(err) {
				t.Fatal(err)
			}
			err := f.projects.RecoverPendingProjectFileOperations()
			if err == nil || !strings.Contains(err.Error(), wanted) || !strings.Contains(err.Error(), op.livePath) {
				t.Fatalf("missing evidence did not report both absolute paths: %v", err)
			}
			if safetyCount(t, f.global, "SELECT COUNT(*) FROM project_file_operations") != 1 {
				t.Fatal("failure deleted durable decision")
			}
			if _, err := os.Stat(op.evidenceDir); err != nil {
				t.Fatalf("failure removed remaining evidence: %v", err)
			}
			if err := copyFileAtomic(saved, wanted); err != nil {
				t.Fatal(err)
			}
			if err := f.projects.RecoverPendingProjectFileOperations(); err != nil {
				t.Fatalf("repair retry failed: %v", err)
			}
			assertRecoveredLifecycle(t, f, op, "restore", stage == "committed")
		})
	}
}

func TestProjectFileJournalRecoveryAfterDirectoryMove(t *testing.T) {
	for _, paths := range []string{"basenames", "legacy_absolute", "windows_upper_drive", "windows_lower_drive"} {
		for _, stage := range []string{"live_removed", "committed"} {
			t.Run(paths+"/"+stage, func(t *testing.T) {
				root := t.TempDir()
				f, p, backupID := prepareJournalLifecycle(t, root, "restore")
				crashJournalLifecycle(t, root, "restore", stage, p.ID, backupID)
				op := journalOperationRow(t, f)
				live, evidence := filepath.Base(op.livePath), filepath.Base(op.evidenceDir)
				switch paths {
				case "legacy_absolute":
					live, evidence = op.livePath, op.evidenceDir
				case "windows_upper_drive":
					live, evidence = `C:\old\projects\`+live, `C:\old\projects\`+evidence
				case "windows_lower_drive":
					live, evidence = `c:\old\projects\`+live, `c:\old\projects\`+evidence
				}
				mustSafetyExec(t, f.global, "UPDATE project_file_operations SET live_path=?,evidence_dir=? WHERE id=?", live, evidence, op.id)
				if err := f.manager.CloseAll(); err != nil {
					t.Fatal(err)
				}
				moved := filepath.Join(root, "moved-projects")
				if err := os.Rename(f.cfg.ProjectsDir, moved); err != nil {
					t.Fatal(err)
				}
				mgr := database.NewProjectDBManager(f.global, moved)
				t.Cleanup(func() { _ = mgr.CloseAll() })
				projects := NewProjectService(f.global, mgr, nil, moved)
				op.livePath = filepath.Join(moved, filepath.Base(op.livePath))
				op.evidenceDir = filepath.Join(moved, filepath.Base(op.evidenceDir))
				// Force committed recovery to use new.ltopo rather than accepting
				// the already-installed live file in its relocated directory.
				if stage == "committed" {
					if err := os.Remove(op.livePath); err != nil {
						t.Fatal(err)
					}
				}
				if err := projects.RecoverPendingProjectFileOperations(); err != nil {
					t.Fatal(err)
				}
				assertRecoveredLifecycle(t, f, op, "restore", stage == "committed")
				if err := projects.RecoverPendingProjectFileOperations(); err != nil {
					t.Fatalf("relocated recovery not idempotent: %v", err)
				}
			})
		}
	}
}
