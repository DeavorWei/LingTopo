package service

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"lingtopo/internal/model"

	"github.com/google/uuid"
)

// A row is committed independently before live is touched. The only commit
// decision is state: registry mutations and committed share one SQLite transaction.
// Rescue copies are immutable; interrupted file copies never consume evidence.
const projectFileJournalDDL = `CREATE TABLE IF NOT EXISTS project_file_operations (
 id TEXT PRIMARY KEY, project_id TEXT NOT NULL UNIQUE,
 kind TEXT NOT NULL CHECK(kind IN ('register','replace','delete')),
 state TEXT NOT NULL CHECK(state IN ('prepared','committed')),
 live_path TEXT NOT NULL, evidence_dir TEXT NOT NULL,
 old_sha256 TEXT NOT NULL, new_sha256 TEXT NOT NULL
)`

type projectFileOperation struct {
	id, projectID, kind, state              string
	livePath, evidenceDir, oldHash, newHash string
}

// Test-only hooks are injected on service instances, never enabled by flags or
// environment in production. Returning an error exercises compensation; tests
// may terminate a helper process here to exercise actual startup recovery.
type projectFileOperationHook func(stage string) error

func projectFileHash(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	h := sha256.New()
	_, readErr := io.Copy(h, f)
	if err := errors.Join(readErr, f.Close()); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func callProjectFileHook(hook projectFileOperationHook, stage string) error {
	if hook != nil {
		return hook(stage)
	}
	return nil
}

// withDurableGlobalConnection makes both decisions FULL synchronous, including
// the prepared transaction. Keep the connection pinned through COMMIT failure
// rollback; a deferred constraint must not leave an active transaction in pool.
func withDurableGlobalConnection(db *sql.DB, apply func(*sql.Conn) error) (err error) {
	conn, err := db.Conn(context.Background())
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, conn.Close()) }()
	var prior int
	if err := conn.QueryRowContext(context.Background(), "PRAGMA synchronous").Scan(&prior); err != nil {
		return err
	}
	if _, err := conn.ExecContext(context.Background(), "PRAGMA synchronous=FULL"); err != nil {
		return err
	}
	defer func() {
		_, restoreErr := conn.ExecContext(context.Background(), fmt.Sprintf("PRAGMA synchronous=%d", prior))
		err = errors.Join(err, restoreErr)
	}()
	return apply(conn)
}

func commitProjectFileTx(conn *sql.Conn, apply func(*sql.Tx) error) error {
	tx, err := conn.BeginTx(context.Background(), nil)
	if err != nil {
		return err
	}
	if err := apply(tx); err != nil {
		return errors.Join(err, tx.Rollback())
	}
	if err := tx.Commit(); err != nil {
		_, rollbackErr := conn.ExecContext(context.Background(), "ROLLBACK")
		return errors.Join(err, rollbackErr)
	}
	return nil
}

// runProjectFileOperation is called with the manager's exclusive file lock. The
// supplied staged file is already migrated, checkpointed and closed. It is copied
// into durable evidence before prepared, so caller staging cleanup is always safe.
func runProjectFileOperation(db *sql.DB, projectID, kind, livePath, stagedPath string, hook projectFileOperationHook, mutate func(*sql.Tx) error) (err error) {
	livePath, err = filepath.Abs(livePath)
	if err != nil {
		return err
	}
	if _, err := db.Exec(projectFileJournalDDL); err != nil {
		return fmt.Errorf("初始化工程文件日志失败: %w", err)
	}
	evidenceDir, err := os.MkdirTemp(filepath.Dir(livePath), ".project-operation-*")
	if err != nil {
		return err
	}
	op := projectFileOperation{id: uuid.NewString(), projectID: projectID, kind: kind, state: "prepared", livePath: livePath, evidenceDir: evidenceDir}
	prepared := false
	defer func() {
		if !prepared {
			err = errors.Join(err, os.RemoveAll(evidenceDir))
		}
	}()
	if kind != "register" {
		if err := copyFileAtomic(livePath, filepath.Join(evidenceDir, "old.ltopo")); err != nil {
			return fmt.Errorf("保存工程原文件证据失败: %w", err)
		}
		op.oldHash, err = projectFileHash(filepath.Join(evidenceDir, "old.ltopo"))
		if err != nil {
			return err
		}
	} else if _, err := os.Stat(livePath); !os.IsNotExist(err) {
		return fmt.Errorf("新工程目标路径已存在或无法检查 %s: %w", livePath, errors.Join(err, errors.New("目标必须不存在")))
	}
	if kind != "delete" {
		if err := copyFileAtomic(stagedPath, filepath.Join(evidenceDir, "new.ltopo")); err != nil {
			return fmt.Errorf("保存工程新文件证据失败: %w", err)
		}
		op.newHash, err = projectFileHash(filepath.Join(evidenceDir, "new.ltopo"))
		if err != nil {
			return err
		}
	}
	if err := withDurableGlobalConnection(db, func(conn *sql.Conn) error {
		return commitProjectFileTx(conn, func(tx *sql.Tx) error {
			_, err := tx.Exec("INSERT INTO project_file_operations(id,project_id,kind,state,live_path,evidence_dir,old_sha256,new_sha256) VALUES(?,?,?,?,?,?,?,?)", op.id, op.projectID, op.kind, op.state, op.livePath, op.evidenceDir, op.oldHash, op.newHash)
			return err
		})
	}); err != nil {
		// PRAGMA restoration may fail after the prepared commit succeeded. Query the
		// durable row before deciding whether deleting rescue evidence is safe.
		var count int
		checkErr := db.QueryRow("SELECT COUNT(*) FROM project_file_operations WHERE id=?", op.id).Scan(&count)
		prepared = checkErr != nil || count != 0
		return errors.Join(fmt.Errorf("持久保存 prepared 工程文件日志失败: %w", err), checkErr)
	}
	prepared = true
	compensate := func(cause error) error {
		// Query persisted state even after COMMIT returned an error. Never guess the
		// transaction outcome from an in-memory boolean or remove rescue copies.
		recoveryErr := recoverProjectFileOperation(db, op)
		return errors.Join(cause, recoveryErr)
	}
	if err := callProjectFileHook(hook, "prepared"); err != nil {
		return compensate(err)
	}
	if err := removeSQLiteSidecars(livePath); err != nil {
		return compensate(err)
	}
	if kind != "register" {
		if err := os.Rename(livePath, filepath.Join(evidenceDir, "displaced.ltopo")); err != nil {
			return compensate(fmt.Errorf("隔离 live 工程文件 %s 失败: %w", livePath, err))
		}
	}
	if err := callProjectFileHook(hook, "live_removed"); err != nil {
		return compensate(err)
	}
	if kind != "delete" {
		if err := copyFileAtomic(filepath.Join(evidenceDir, "new.ltopo"), livePath); err != nil {
			return compensate(err)
		}
	}
	if err := callProjectFileHook(hook, "live_installed"); err != nil {
		return compensate(err)
	}
	if err := withDurableGlobalConnection(db, func(conn *sql.Conn) error {
		return commitProjectFileTx(conn, func(tx *sql.Tx) error {
			if err := mutate(tx); err != nil {
				return err
			}
			if err := callProjectFileHook(hook, "registry_mutated"); err != nil {
				return err
			}
			result, err := tx.Exec("UPDATE project_file_operations SET state='committed' WHERE id=? AND state='prepared'", op.id)
			if err != nil {
				return err
			}
			n, err := result.RowsAffected()
			if err != nil || n != 1 {
				return errors.Join(err, errors.New("工程文件日志状态丢失"))
			}
			return callProjectFileHook(hook, "commit_ready")
		})
	}); err != nil {
		return compensate(fmt.Errorf("提交工程注册表和文件决策失败: %w", err))
	}
	if err := callProjectFileHook(hook, "committed"); err != nil {
		return err
	}
	return recoverProjectFileOperation(db, op)
}

func recoverProjectFileOperation(db *sql.DB, op projectFileOperation) error {
	if err := db.QueryRow("SELECT state FROM project_file_operations WHERE id=?", op.id).Scan(&op.state); err != nil {
		return fmt.Errorf("读取工程文件决策失败（证据 %s）: %w", op.evidenceDir, err)
	}
	desiredHash, evidence := op.oldHash, filepath.Join(op.evidenceDir, "old.ltopo")
	if op.state == "committed" {
		desiredHash, evidence = op.newHash, filepath.Join(op.evidenceDir, "new.ltopo")
	} else if op.state != "prepared" {
		return fmt.Errorf("工程文件日志状态无效 %s（证据 %s）", op.state, op.evidenceDir)
	}
	// Verify the registry outcome before changing any file. A damaged journal or
	// externally edited registry must not silently select a different project.
	var filename string
	registryErr := db.QueryRow("SELECT db_filename FROM projects_registry WHERE id=?", op.projectID).Scan(&filename)
	if desiredHash == "" {
		if registryErr != sql.ErrNoRows {
			return fmt.Errorf("工程文件日志与注册表不一致（%s，证据 %s）: %w", op.livePath, op.evidenceDir, errors.Join(registryErr, errors.New("预期工程未登记")))
		}
	} else {
		if registryErr != nil || filepath.Base(filename) != filepath.Base(op.livePath) {
			return fmt.Errorf("工程文件日志与注册表不一致（%s，证据 %s）: %w", op.livePath, op.evidenceDir, errors.Join(registryErr, errors.New("预期工程文件登记存在")))
		}
	}
	if desiredHash == "" {
		if err := removeSQLiteSidecars(op.livePath); err != nil {
			return err
		}
		if err := os.Remove(op.livePath); err != nil && !os.IsNotExist(err) {
			return fmt.Errorf("收尾工程文件 %s 失败（证据 %s）: %w", op.livePath, op.evidenceDir, err)
		}
	} else {
		liveHash, liveErr := projectFileHash(op.livePath)
		if liveErr != nil || liveHash != desiredHash {
			rescueHash, rescueErr := projectFileHash(evidence)
			if rescueErr != nil || rescueHash != desiredHash {
				return fmt.Errorf("工程文件恢复缺少有效证据，请保留日志并检查 live=%s、证据=%s: %w", op.livePath, evidence, errors.Join(rescueErr, errors.New("文件缺失或 SHA256 不匹配")))
			}
			if err := removeSQLiteSidecars(op.livePath); err != nil {
				return err
			}
			if err := copyFileAtomic(evidence, op.livePath); err != nil {
				return fmt.Errorf("恢复工程文件 %s 失败（证据 %s）: %w", op.livePath, evidence, err)
			}
		}
	}
	// A partial cleanup can be retried: the desired live hash is itself sufficient
	// evidence after installation, even if cleanup already removed rescue copies.
	if err := os.RemoveAll(op.evidenceDir); err != nil {
		return fmt.Errorf("工程文件已恢复但清理证据目录 %s 失败: %w", op.evidenceDir, err)
	}
	if err := withDurableGlobalConnection(db, func(conn *sql.Conn) error {
		return commitProjectFileTx(conn, func(tx *sql.Tx) error {
			_, err := tx.Exec("DELETE FROM project_file_operations WHERE id=?", op.id)
			return err
		})
	}); err != nil {
		return fmt.Errorf("工程文件已恢复但清理日志失败（live=%s）: %w", op.livePath, err)
	}
	return nil
}

func (s *ProjectService) registerStagedProject(meta *model.ProjectRegistry, filename, stagedPath, now string, templates []model.DeviceTemplate) (int, error) {
	count := 0
	err := s.projMgr.WithFileOperations(func() error {
		return runProjectFileOperation(s.globalDB, meta.ID, "register", filepath.Join(s.projectsDir, filename), stagedPath, s.fileOperationHook, func(tx *sql.Tx) error {
			var err error
			count, err = syncEmbeddedTemplatesTx(tx, templates)
			if err != nil {
				return fmt.Errorf("同步导入工程设备模板失败: %w", err)
			}
			_, err = tx.Exec("INSERT INTO projects_registry(id,name,db_filename,project_code,customer,author,version,description,last_opened_at,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?,?,?)",
				meta.ID, meta.Name, filename, meta.ProjectCode, meta.Customer, meta.Author, meta.Version, meta.Description, now, now, now)
			return err
		})
	})
	return count, err
}

// RecoverPendingProjectFileOperations must finish before accepting project
// traffic. prepared restores the old state; committed finishes the new state.
// Unrecoverable evidence is retained with its absolute path in the error.
func (s *ProjectService) RecoverPendingProjectFileOperations() error {
	return s.projMgr.WithFileOperations(func() error {
		if _, err := s.globalDB.Exec(projectFileJournalDDL); err != nil {
			return err
		}
		rows, err := s.globalDB.Query("SELECT id,project_id,kind,state,live_path,evidence_dir,old_sha256,new_sha256 FROM project_file_operations ORDER BY id")
		if err != nil {
			return err
		}
		var ops []projectFileOperation
		for rows.Next() {
			var op projectFileOperation
			if err := rows.Scan(&op.id, &op.projectID, &op.kind, &op.state, &op.livePath, &op.evidenceDir, &op.oldHash, &op.newHash); err != nil {
				_ = rows.Close()
				return err
			}
			ops = append(ops, op)
		}
		if err := errors.Join(rows.Err(), rows.Close()); err != nil {
			return err
		}
		root, err := filepath.Abs(s.projectsDir)
		if err != nil {
			return err
		}
		var errs []error
		for _, op := range ops {
			if filepath.Dir(op.livePath) != root || filepath.Dir(op.evidenceDir) != root || !strings.HasPrefix(filepath.Base(op.evidenceDir), ".project-operation-") || filepath.Base(op.livePath) == "." {
				errs = append(errs, fmt.Errorf("工程文件日志路径无效，请保留记录 %s: live=%s、证据=%s", op.id, op.livePath, op.evidenceDir))
				continue
			}
			if err := recoverProjectFileOperation(s.globalDB, op); err != nil {
				errs = append(errs, err)
			}
		}
		return errors.Join(errs...)
	})
}
