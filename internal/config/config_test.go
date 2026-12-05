package config

import (
	"os"
	"path/filepath"
	"testing"
)

// TestEnsureWritable 验证探针文件不会残留，遇到「父路径是文件」时返回 false。
func TestEnsureWritable(t *testing.T) {
	dir := t.TempDir()
	if !EnsureWritable(dir) {
		t.Fatal("临时目录应该可写")
	}
	if _, err := os.Stat(filepath.Join(dir, ".write-probe")); !os.IsNotExist(err) {
		t.Fatalf("探针文件应该被删掉，stat err = %v", err)
	}

	// 拿一个普通文件当目录用，MkdirAll 必然失败。
	blocker := filepath.Join(dir, "blocker")
	if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if EnsureWritable(filepath.Join(blocker, "child")) {
		t.Fatal("父路径是文件时应返回 false")
	}
}

// TestDirFallsBackWhenEnvUnwritable 验证指定的目录不可写时会自动退到下一个候选。
//
// 注意：Dir() 结果会被缓存，所以这个测试要在其它调用 Dir() 的测试之前跑。
func TestDirFallsBackWhenEnvUnwritable(t *testing.T) {
	dir := t.TempDir()
	blocker := filepath.Join(dir, "blocker")
	if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}

	// 指定一个「父路径是文件」的目录，必然不可写。
	t.Setenv(EnvConfigDir, filepath.Join(blocker, "child"))

	got, err := Dir()
	if err != nil {
		t.Fatalf("应回退到可写目录，而不是报错: %v", err)
	}
	if !EnsureWritable(got) {
		t.Fatalf("回退目录也应可写，得到 %s", got)
	}

	if err := Save(Default()); err != nil {
		t.Fatalf("保存到回退目录应成功: %v", err)
	}
	path, err := Path()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("配置文件应存在: %v", err)
	}

	loaded, err := Load()
	if err != nil {
		t.Fatalf("读回配置应成功: %v", err)
	}
	if loaded.WorkMinutes != Default().WorkMinutes {
		t.Fatalf("读回的 WorkMinutes 应为 %d，得到 %d", Default().WorkMinutes, loaded.WorkMinutes)
	}
}
