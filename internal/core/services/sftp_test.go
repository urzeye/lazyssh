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

package services

import (
	"errors"
	"os"
	"os/exec"
	"slices"
	"testing"

	"go.uber.org/zap"
)

func TestSFTPUsesSelectedConfigAndNativeStdio(t *testing.T) {
	svc := NewServerService(zap.NewNop().Sugar(), mockServerRepository{}).(*serverService)
	var lastCmd *exec.Cmd
	svc.sftpCommand = func(args ...string) *exec.Cmd {
		if !slices.Equal(args, []string{"-F", "/tmp/test-config", "--", "prod"}) {
			t.Fatalf("SFTP args: %q", args)
		}
		cmd := exec.Command(os.Args[0], "-test.run=^TestCommandHelper$")
		cmd.Env = append(os.Environ(), "LAZYSSH_TEST_CMD_HELPER=exit", "LAZYSSH_TEST_EXIT_CODE=255")
		lastCmd = cmd
		return cmd
	}
	err := svc.SFTP("prod")
	var exitErr *exec.ExitError
	if !errors.As(err, &exitErr) || exitErr.ExitCode() != 255 {
		t.Fatalf("SFTP exit error lost: %v", err)
	}
	if lastCmd.Stdin != os.Stdin || lastCmd.Stdout != os.Stdout || lastCmd.Stderr != os.Stderr || lastCmd.WaitDelay != 0 {
		t.Fatal("SFTP did not attach native stdio without WaitDelay")
	}
}
