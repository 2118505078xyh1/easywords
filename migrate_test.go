package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// writeStorage 造一个 NSGo 格式的存档文件。
func writeStorage(t *testing.T, dir string, entries map[string]string) string {
	t.Helper()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(entries)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, storageFileName)
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// 旧 app id 的存档应被搬到新目录，且内容一字不差。
func TestMigrateLegacyStorageMovesArchive(t *testing.T) {
	root := t.TempDir()
	newDir := filepath.Join(root, "dev.nsgo.easywords")
	oldDir := filepath.Join(root, "dev.nsgo.cardgo")
	entries := map[string]string{"cardgo": `{"cards":[{"id":"w1"}]}`}
	writeStorage(t, oldDir, entries)

	n := migrateLegacyStorage(newDir)
	if n != 1 {
		t.Fatalf("migrated %d entries, want 1", n)
	}
	got, err := readStorageFile(filepath.Join(newDir, storageFileName))
	if err != nil {
		t.Fatalf("new archive unreadable: %v", err)
	}
	if got["cardgo"] != entries["cardgo"] {
		t.Fatalf("content changed: %q", got["cardgo"])
	}
	// 旧目录应改名留档，而不是被删掉。
	if _, err := os.Stat(oldDir); err == nil {
		t.Error("old directory should have been renamed aside")
	}
	if _, err := os.Stat(oldDir + ".migrated"); err != nil {
		t.Errorf("old directory not kept as .migrated: %v", err)
	}
}

// 新目录已有存档时不搬：否则会覆盖用户的新数据。
func TestMigrateSkipsWhenNewArchiveExists(t *testing.T) {
	root := t.TempDir()
	newDir := filepath.Join(root, "dev.nsgo.easywords")
	oldDir := filepath.Join(root, "dev.nsgo.cardgo")
	writeStorage(t, newDir, map[string]string{"cardgo": "new"})
	writeStorage(t, oldDir, map[string]string{"cardgo": "old"})

	if n := migrateLegacyStorage(newDir); n != 0 {
		t.Fatalf("migrated %d entries, want 0 when the new archive exists", n)
	}
	got, _ := readStorageFile(filepath.Join(newDir, storageFileName))
	if got["cardgo"] != "new" {
		t.Fatalf("new archive overwritten: %q", got["cardgo"])
	}
}

// 没有旧存档时安静返回，不报错。
func TestMigrateWithoutLegacyIsNoop(t *testing.T) {
	root := t.TempDir()
	newDir := filepath.Join(root, "dev.nsgo.easywords")
	if n := migrateLegacyStorage(newDir); n != 0 {
		t.Fatalf("migrated %d entries, want 0", n)
	}
	if _, err := os.Stat(filepath.Join(newDir, storageFileName)); err == nil {
		t.Error("migration should not create an archive when there is nothing to move")
	}
}

// 重复迁移是安全的：第二次什么也不做。
func TestMigrateIsIdempotent(t *testing.T) {
	root := t.TempDir()
	newDir := filepath.Join(root, "dev.nsgo.easywords")
	oldDir := filepath.Join(root, "dev.nsgo.cardgo")
	writeStorage(t, oldDir, map[string]string{"cardgo": "payload"})

	if n := migrateLegacyStorage(newDir); n != 1 {
		t.Fatalf("first migration moved %d, want 1", n)
	}
	if n := migrateLegacyStorage(newDir); n != 0 {
		t.Fatalf("second migration moved %d, want 0", n)
	}
	got, _ := readStorageFile(filepath.Join(newDir, storageFileName))
	if got["cardgo"] != "payload" {
		t.Fatalf("content changed: %q", got["cardgo"])
	}
}

// legacyDataDir 由当前数据目录推出旧 app id 的目录。
func TestLegacyDataDir(t *testing.T) {
	root := t.TempDir()
	newDir := filepath.Join(root, "dev.nsgo.easywords")
	if err := os.MkdirAll(filepath.Join(root, "dev.nsgo.cardgo"), 0o700); err != nil {
		t.Fatal(err)
	}
	got := legacyDataDir(newDir, "dev.nsgo.cardgo")
	want := filepath.Join(root, "dev.nsgo.cardgo")
	if got != want {
		t.Fatalf("legacyDataDir = %q, want %q", got, want)
	}
	// 不存在的旧目录返回空串。
	if legacyDataDir(newDir, "dev.nsgo.nope") != "" {
		t.Error("missing legacy dir should give an empty path")
	}
}
