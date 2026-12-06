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

//go:build windows

package services

import (
	"context"
	"errors"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const activeSessionsTimeout = 10 * time.Second

func hasRunningSSHProcess() (bool, error) {
	snapshot, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return false, err
	}
	defer func() { _ = windows.CloseHandle(snapshot) }()

	var entry windows.ProcessEntry32
	// #nosec G103 -- Win32 ProcessEntry32 requires setting Size to unsafe.Sizeof(entry).
	entry.Size = uint32(unsafe.Sizeof(entry))

	if err := windows.Process32First(snapshot, &entry); err != nil {
		if errors.Is(err, windows.ERROR_NO_MORE_FILES) {
			return false, nil
		}
		return false, err
	}

	for {
		if strings.EqualFold(windows.UTF16ToString(entry.ExeFile[:]), "ssh.exe") {
			return true, nil
		}
		if err := windows.Process32Next(snapshot, &entry); err != nil {
			if errors.Is(err, windows.ERROR_NO_MORE_FILES) {
				return false, nil
			}
			return false, err
		}
	}
}

func listProcesses() ([]processInfo, error) {
	// Fast-path: avoid spawning PowerShell every 10s when no ssh.exe exists.
	if hasSSH, err := hasRunningSSHProcess(); err == nil && !hasSSH {
		return []processInfo{}, nil
	}

	ctx, cancel := context.WithTimeout(context.Background(), activeSessionsTimeout)
	defer cancel()

	const command = "Get-CimInstance Win32_Process -Filter \"Name = 'ssh.exe'\" | " +
		"ForEach-Object { [string]$_.ProcessId + \"`t\" + $_.CommandLine }"
	cmd := exec.CommandContext(ctx, "powershell.exe", "-NoProfile", "-NonInteractive", "-Command", command)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	out, err := cmd.Output()
	if err != nil {
		return nil, err
	}

	processes := make([]processInfo, 0)
	for _, line := range strings.Split(string(out), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		pidText, commandLine, ok := strings.Cut(line, "\t")
		if !ok {
			continue
		}
		pid, err := strconv.Atoi(strings.TrimSpace(pidText))
		if err != nil {
			continue
		}
		commandLine = strings.TrimSpace(commandLine)
		processes = append(processes, processInfo{
			PID:     pid,
			Args:    splitWindowsCommandLine(commandLine),
			Command: commandLine,
		})
	}
	return processes, nil
}
