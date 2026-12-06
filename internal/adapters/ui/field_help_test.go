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

package ui

import (
	"testing"
)

func TestGetFieldHelp(t *testing.T) {
	tests := []struct {
		name      string
		fieldName string
		wantNil   bool
		checkFunc func(*FieldHelp) bool
	}{
		{
			name:      "Host field should have help",
			fieldName: "Host",
			wantNil:   false,
			checkFunc: func(h *FieldHelp) bool {
				return h.Field == "Host" &&
					h.Description != "" &&
					h.Syntax != "" &&
					len(h.Examples) > 0
			},
		},
		{
			name:      "ProxyJump field should have help with version info",
			fieldName: "ProxyJump",
			wantNil:   false,
			checkFunc: func(h *FieldHelp) bool {
				return h.Field == "ProxyJump" &&
					h.Since != "" &&
					h.Category == "Connection"
			},
		},
		{
			name:      "LocalForward field should have correct category",
			fieldName: "LocalForward",
			wantNil:   false,
			checkFunc: func(h *FieldHelp) bool {
				return h.Category == "Forwarding"
			},
		},
		{
			name:      "Unknown field should return nil",
			fieldName: "NonExistentField",
			wantNil:   true,
			checkFunc: nil,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			help := GetFieldHelp(tt.fieldName)

			if tt.wantNil {
				if help != nil {
					t.Errorf("GetFieldHelp(%s) = %v, want nil", tt.fieldName, help)
				}
				return
			}

			if help == nil {
				t.Errorf("GetFieldHelp(%s) = nil, want non-nil", tt.fieldName)
				return
			}

			if tt.checkFunc != nil && !tt.checkFunc(help) {
				t.Errorf("GetFieldHelp(%s) returned help that doesn't match expected criteria", tt.fieldName)
			}
		})
	}
}

func TestHelpContent(t *testing.T) {
	// Test that critical fields have comprehensive help
	criticalFields := []string{
		"Host", "Port", "User", "ProxyJump", "LocalForward",
		"ControlMaster", "StrictHostKeyChecking",
	}

	for _, field := range criticalFields {
		help := GetFieldHelp(field)
		if help == nil {
			t.Errorf("Critical field %s has no help", field)
			continue
		}

		if help.Description == "" {
			t.Errorf("Field %s has no description", field)
		}

		if help.Syntax == "" && len(help.Examples) == 0 {
			t.Errorf("Field %s has neither syntax nor examples", field)
		}

		if help.Default == "" {
			t.Logf("Warning: Field %s has no default value specified", field)
		}
	}
}
