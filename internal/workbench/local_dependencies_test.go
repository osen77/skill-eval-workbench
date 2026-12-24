package workbench

import (
	"os"
	"path/filepath"
	"testing"
)

func TestAttachLocalDependencies(t *testing.T) {
	dir := t.TempDir()
	source := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, ".claude", "skills"), 0700); err != nil {
		t.Fatal(err)
	}
	cfg := providerConfig(dir, "test", 1, "ppt-test", false)
	d := localDependencies{ImageSkill: source, BunPath: "/usr/local/bin/bun"}
	if err := attachLocalDependencies(dir, d, cfg); err != nil {
		t.Fatal(err)
	}
	target, err := os.Readlink(filepath.Join(dir, ".claude", "skills", "images-gen"))
	if err != nil || target != source {
		t.Fatal(target, err)
	}
	skills := cfg["skills"].([]string)
	if len(skills) != 2 || skills[1] != "images-gen" {
		t.Fatal(skills)
	}
	hasBash := false
	for _, rule := range cfg["custom_allowed_tools"].([]string) {
		hasBash = hasBash || rule == "Bash"
	}
	if !hasBash {
		t.Fatal("generation requires Bash permission")
	}
	readonly := providerConfig(dir, "test", 1, "judge", true)
	for _, rule := range readonly["custom_allowed_tools"].([]string) {
		if rule == "Bash" {
			t.Fatal("judge gained Bash permission")
		}
	}
	if len(readonly["skills"].([]string)) != 1 {
		t.Fatal("judge gained image skill")
	}
}
