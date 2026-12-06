// Copyright 2025.
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package main

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"

	"github.com/urzeye/lazyssh/internal/core/domain"
	"github.com/urzeye/lazyssh/internal/core/ports"
	"go.uber.org/zap"
)

type directService struct {
	ports.ServerService
	selected string
	err      error
}

func (s *directService) ListServers(string) ([]domain.Server, error) {
	return []domain.Server{{Alias: "prod", Aliases: []string{"prod", "alternate"}}}, nil
}
func (s *directService) SSH(alias string) error { s.selected = alias; return s.err }

func TestDirectConnectionRequiresExactAlias(t *testing.T) {
	s := &directService{}
	if err := connectAlias(s, "pro"); err == nil || s.selected != "" {
		t.Fatal("connected using fuzzy alias")
	}
	if err := connectAlias(s, "alternate"); err != nil || s.selected != "alternate" {
		t.Fatalf("alternate alias: %s %v", s.selected, err)
	}
	s.err = errors.New("SSH failed")
	if !errors.Is(connectAlias(s, "prod"), s.err) {
		t.Fatal("SSH error lost")
	}
}

func TestCLIRejectsConflictingSelection(t *testing.T) {
	for _, args := range [][]string{
		{"first", "second"},
		{"prod", "--filter", "other"},
		{"--connect", "prod", "--filter", "prod"},
		{"--connect="},
	} {
		cmd := newRootCommand(zap.NewNop().Sugar(), t.TempDir())
		cmd.SetArgs(args)
		if err := cmd.Execute(); err == nil {
			t.Errorf("accepted %v", args)
		}
	}
}

func TestCLIExitHelper(_ *testing.T) {
	codeStr := os.Getenv("LAZYSSH_CLI_TEST_EXIT_CODE")
	if codeStr == "" {
		return
	}
	code, err := strconv.Atoi(codeStr)
	if err != nil {
		os.Exit(1)
	}
	os.Exit(code)
}

func TestHandleCommandError(t *testing.T) {
	t.Run("exit error propagates code without re-printing to stderr", func(t *testing.T) {
		cmd := exec.Command(os.Args[0], "-test.run=^TestCLIExitHelper$")
		cmd.Env = append(os.Environ(), "LAZYSSH_CLI_TEST_EXIT_CODE=42")
		err := cmd.Run()
		if err == nil {
			t.Fatal("expected non-zero exit error")
		}

		var stderr bytes.Buffer
		if code := handleCommandError(err, &stderr); code != 42 {
			t.Fatalf("handleCommandError() = %d, want 42", code)
		}
		if stderr.Len() != 0 {
			t.Fatalf("expected empty stderr for ExitError, got %q", stderr.String())
		}
	})

	t.Run("non-exit error prints message and returns 1", func(t *testing.T) {
		var stderr bytes.Buffer
		if code := handleCommandError(errors.New("no configured host"), &stderr); code != 1 {
			t.Fatalf("handleCommandError() = %d, want 1", code)
		}
		if !strings.Contains(stderr.String(), "no configured host") {
			t.Fatalf("stderr = %q, want error message", stderr.String())
		}
	})
}
