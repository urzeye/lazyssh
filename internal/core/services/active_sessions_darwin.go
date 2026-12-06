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

//go:build darwin

package services

import (
	"os"
	"strings"

	"golang.org/x/sys/unix"
)

func listProcesses() ([]processInfo, error) {
	kprocs, err := unix.SysctlKinfoProcSlice("kern.proc.uid", os.Getuid())
	if err != nil {
		return nil, err
	}

	processes := make([]processInfo, 0)
	for _, kp := range kprocs {
		comm := unix.ByteSliceToString(kp.Proc.P_comm[:])
		if !strings.EqualFold(comm, "ssh") {
			continue
		}

		pid := int(kp.Proc.P_pid)
		raw, err := unix.SysctlRaw("kern.procargs2", pid)
		if err != nil {
			continue
		}
		args, ok := parseDarwinProcArgs2(raw)
		if !ok || len(args) == 0 {
			continue
		}
		processes = append(processes, processInfo{
			PID:     pid,
			Args:    args,
			Command: strings.Join(args, " "),
		})
	}
	return processes, nil
}
