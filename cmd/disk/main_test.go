package main

import (
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestModeCLI(t *testing.T) {
	name := "disk"
	goName := "go"
	if runtime.GOOS == "windows" {
		name += ".exe"
		goName += ".exe"
	}
	bin := filepath.Join(t.TempDir(), name)
	goBin := filepath.Join(runtime.GOROOT(), "bin", goName)
	if output, err := exec.CommandContext(t.Context(), goBin, "build", "-o", bin, ".").CombinedOutput(); err != nil {
		t.Fatalf("build disk: %v\n%s", err, output)
	}

	t.Run("help", func(t *testing.T) {
		cmd := exec.CommandContext(t.Context(), bin, "-h")
		cmd.Dir = t.TempDir()
		output, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("help failed: %v\n%s", err, output)
		}
		if !strings.Contains(string(output), "Execution method: scan, advisor, clean") {
			t.Errorf("help does not list the actual modes: %s", output)
		}
	})

	for _, lang := range []struct{ code, message string }{
		{"en", "Command line parameter m error"},
		{"zh", "命令行参数m错误"},
	} {
		for _, mode := range []string{"unknown", "advice"} {
			t.Run(lang.code+"/"+mode, func(t *testing.T) {
				cmd := exec.CommandContext(t.Context(), bin, "-m="+mode, "-l="+lang.code)
				cmd.Dir = t.TempDir()
				output, err := cmd.CombinedOutput()
				if exitErr, ok := err.(*exec.ExitError); !ok || exitErr.ExitCode() != 1 {
					t.Errorf("invalid mode should exit with code 1, got %v", err)
				}
				for _, want := range []string{lang.message, "scan", "advisor", "clean"} {
					if !strings.Contains(string(output), want) {
						t.Errorf("error message missing %q: %s", want, output)
					}
				}
			})
		}
	}
}

func TestGetEnvOrDefault(t *testing.T) {
	t.Run("malformed", func(t *testing.T) {
		const envKey = "TEST_DISK_ENV_MALFORMED"
		const defaultVal = 50
		t.Setenv(envKey, "abc")

		got, err := getEnvOrDefault(envKey, defaultVal)
		if err == nil {
			t.Fatalf("getEnvOrDefault(%q, %d) expected non-nil error, got nil", envKey, defaultVal)
		}
		if got != defaultVal {
			t.Errorf("getEnvOrDefault(%q, %d) = %d, want %d", envKey, defaultVal, got, defaultVal)
		}
	})
}
