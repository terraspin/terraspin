package main

import (
	"bytes"
	"flag"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

var updateGolden = flag.Bool("update", false, "update CLI golden files")

func TestCLIGolden(t *testing.T) {
	repoRoot, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	binary := filepath.Join(t.TempDir(), "terraspin")
	build := exec.Command("go", "build", "-o", binary, ".")
	build.Dir = filepath.Join(repoRoot, "cmd", "terraspin")
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build CLI: %v\n%s", err, output)
	}

	fixtures, err := filepath.Glob(filepath.Join(repoRoot, "testdata", "*.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, fixture := range fixtures {
		name := filepath.Base(fixture)
		for _, format := range []string{"text", "json", "markdown"} {
			t.Run("analyze/"+name+"/"+format, func(t *testing.T) {
				goldenOutput(t, repoRoot, filepath.Join("analyze", name+"."+format), runGoldenCLI(t, binary, "--no-ai", "--format", format, fixture))
			})
		}
	}
	for _, fixture := range []string{"aws/rds_insecure/plan.json", "aws/sg_no_inline_ingress/plan.json"} {
		relative := strings.TrimPrefix(filepath.ToSlash(filepath.Dir(fixture)), "aws/")
		name := "aws-" + strings.ReplaceAll(relative, "/", "-")
		t.Run("analyze/"+name+"/text", func(t *testing.T) {
			goldenOutput(t, repoRoot, filepath.Join("analyze", name+".text"), runGoldenCLI(t, binary, "--no-ai", filepath.Join(repoRoot, "testdata", fixture)))
		})
	}

	sshFixture := filepath.Join(repoRoot, "testdata", "aws", "sg_open_ssh_world", "plan.json")
	for _, format := range []string{"text", "json", "markdown"} {
		t.Run("analyze/aws-sg_open_ssh_world/"+format, func(t *testing.T) {
			goldenOutput(t, repoRoot, filepath.Join("analyze", "aws-sg_open_ssh_world."+format), runGoldenCLI(t, binary, "--no-ai", "--format", format, sshFixture))
		})
	}

	for _, format := range []string{"text", "json", "markdown"} {
		t.Run("diff/sensitive-collections/"+format, func(t *testing.T) {
			goldenOutput(t, repoRoot, filepath.Join("diff", "sensitive-collections."+format), runGoldenCLI(t, binary,
				"diff", "--no-ai", "--format", format,
				filepath.Join(repoRoot, "testdata", "plan_with_sensitive_collections_a.json"),
				filepath.Join(repoRoot, "testdata", "plan_with_sensitive_collections_b.json"),
			))
		})
	}
}

func TestCLITextFixturesHaveCleanWhitespace(t *testing.T) {
	repoRoot, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	binary := filepath.Join(t.TempDir(), "terraspin")
	build := exec.Command("go", "build", "-o", binary, ".")
	build.Dir = filepath.Join(repoRoot, "cmd", "terraspin")
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build CLI: %v\n%s", err, output)
	}

	dataDir := filepath.Join(repoRoot, "testdata")
	var fixtures []string
	if err := filepath.WalkDir(dataDir, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() || filepath.Ext(path) != ".json" {
			return nil
		}
		rel, err := filepath.Rel(dataDir, path)
		if err != nil {
			return err
		}
		isPlan := filepath.Base(path) == "plan.json" || filepath.Dir(rel) == "." && strings.HasPrefix(filepath.Base(path), "plan") || filepath.Base(path) == "hostile_address_plan.json"
		if isPlan {
			fixtures = append(fixtures, path)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	for _, fixture := range fixtures {
		t.Run(filepath.Base(filepath.Dir(fixture))+"/"+filepath.Base(fixture), func(t *testing.T) {
			output := runGoldenCLI(t, binary, "--no-ai", fixture)
			if strings.HasSuffix(string(output), "\n\n") {
				t.Fatal("text output ends with a blank line")
			}
			lines := strings.Split(strings.TrimSuffix(string(output), "\n"), "\n")
			previousBlank := false
			for i, line := range lines {
				if strings.TrimRight(line, " \t") != line {
					t.Errorf("line %d has trailing whitespace: %q", i+1, line)
				}
				blank := line == ""
				if blank && previousBlank {
					t.Fatalf("two consecutive blank lines in output:\n%s", output)
				}
				previousBlank = blank
			}
		})
	}
}

func TestCLIOutputStable(t *testing.T) {
	repoRoot, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	binary := filepath.Join(t.TempDir(), "terraspin")
	build := exec.Command("go", "build", "-o", binary, ".")
	build.Dir = filepath.Join(repoRoot, "cmd", "terraspin")
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build CLI: %v\n%s", err, output)
	}
	fixtures, err := filepath.Glob(filepath.Join(repoRoot, "testdata", "*.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, fixture := range fixtures {
		for _, format := range []string{"text", "json", "markdown"} {
			t.Run(filepath.Base(fixture)+"/"+format, func(t *testing.T) {
				outputs := map[string]struct{}{}
				for range 50 {
					outputs[string(runGoldenCLI(t, binary, "--no-ai", "--format", format, fixture))] = struct{}{}
				}
				if len(outputs) != 1 {
					t.Fatalf("unique outputs = %d, want 1", len(outputs))
				}
			})
		}
	}
	for _, pair := range [][2]string{{"plan_with_sensitive_collections_a.json", "plan_with_sensitive_collections_b.json"}, {"plan.json", "plan_with_modules.json"}, {"plan_blast_fanout.json", "plan.json"}} {
		for _, format := range []string{"text", "json", "markdown"} {
			t.Run("diff/"+pair[0]+"-"+pair[1]+"/"+format, func(t *testing.T) {
				outputs := map[string]struct{}{}
				for range 50 {
					outputs[string(runGoldenCLI(t, binary, "diff", "--no-ai", "--format", format, filepath.Join(repoRoot, "testdata", pair[0]), filepath.Join(repoRoot, "testdata", pair[1])))] = struct{}{}
				}
				if len(outputs) != 1 {
					t.Fatalf("unique outputs = %d, want 1", len(outputs))
				}
			})
		}
	}
}

func runGoldenCLI(t *testing.T, binary string, args ...string) []byte {
	t.Helper()
	cmd := exec.Command(binary, args...)
	cmd.Dir = t.TempDir()
	cmd.Env = append(os.Environ(), "ANTHROPIC_API_KEY=", "OPENAI_API_KEY=")
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("run CLI: %v\n%s", err, output)
	}
	return output
}

func goldenOutput(t *testing.T, repoRoot, name string, got []byte) {
	t.Helper()
	got = []byte(strings.TrimRight(string(got), "\n") + "\n")
	path := filepath.Join(repoRoot, "testdata", "golden", name+".golden")
	if *updateGolden {
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, got, 0644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read golden %s: %v (run go test ./cmd/terraspin -run TestCLIGolden -update)", name, err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("golden %s differs\nwant:\n%s\ngot:\n%s", name, strings.TrimSpace(string(want)), strings.TrimSpace(string(got)))
	}
}
