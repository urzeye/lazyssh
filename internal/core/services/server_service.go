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
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode"

	"github.com/urzeye/lazyssh/internal/core/domain"
	"github.com/urzeye/lazyssh/internal/core/ports"
	"go.uber.org/zap"
)

var (
	aliasPattern = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)
	hostPattern  = regexp.MustCompile(`^[A-Za-z0-9._%-]+$`)
)

const (
	pingResolveTimeout      = 3 * time.Second
	forwardStderrLimit      = 2048
	forwardStartupCheckWait = 200 * time.Millisecond
)

type serverService struct {
	serverRepository  ports.ServerRepository
	logger            *zap.SugaredLogger
	sshCommand        func(args ...string) *exec.Cmd
	sshCommandContext func(ctx context.Context, args ...string) *exec.Cmd
	sftpCommand       func(args ...string) *exec.Cmd

	fwMu     sync.Mutex
	forwards map[string][]*os.Process
}

// NewServerService creates a new instance of serverService.
func NewServerService(logger *zap.SugaredLogger, sr ports.ServerRepository) ports.ServerService {
	return &serverService{
		logger:           logger,
		serverRepository: sr,
		forwards:         make(map[string][]*os.Process),
		sshCommand: func(args ...string) *exec.Cmd {
			// #nosec G204 -- arguments are passed directly to the system OpenSSH client.
			return exec.Command("ssh", args...)
		},
		sshCommandContext: func(ctx context.Context, args ...string) *exec.Cmd {
			// #nosec G204 -- arguments are passed directly to the system OpenSSH client.
			return exec.CommandContext(ctx, "ssh", args...)
		},
		sftpCommand: func(args ...string) *exec.Cmd {
			// #nosec G204 -- arguments are passed directly to the system SFTP client.
			return exec.Command("sftp", args...)
		},
	}
}

// ListServers returns a list of servers sorted with pinned on top.
func (s *serverService) ListServers(query string) ([]domain.Server, error) {
	servers, err := s.serverRepository.ListServers()
	if err != nil {
		s.logger.Errorw("failed to list servers", "error", err)
		return nil, err
	}

	query = strings.TrimSpace(query)
	if query == "" {
		sortServersByDefault(servers)
		return servers, nil
	}

	return rankServersForQuery(servers, query), nil
}

// GetHostConfig returns the directives declared directly in a single host block.
func (s *serverService) GetHostConfig(server domain.Server) (domain.Server, error) {
	declared, err := s.serverRepository.GetHostConfig(server)
	if err != nil {
		s.logger.Errorw("failed to get host config", "error", err, "alias", server.Alias)
		return domain.Server{}, err
	}
	return declared, nil
}

func sortServersByDefault(servers []domain.Server) {
	sort.SliceStable(servers, func(i, j int) bool {
		pi := !servers[i].PinnedAt.IsZero()
		pj := !servers[j].PinnedAt.IsZero()
		if pi != pj {
			return pi
		}
		if pi && pj {
			return servers[i].PinnedAt.After(servers[j].PinnedAt)
		}
		return strings.ToLower(servers[i].Alias) < strings.ToLower(servers[j].Alias)
	})
}

func rankServersForQuery(servers []domain.Server, query string) []domain.Server {
	type scoredServer struct {
		server domain.Server
		score  int
	}

	scored := make([]scoredServer, 0, len(servers))
	for _, server := range servers {
		score := computeServerScore(server, query)
		if score > 0 {
			scored = append(scored, scoredServer{
				server: server,
				score:  score,
			})
		}
	}

	sort.SliceStable(scored, func(i, j int) bool {
		if scored[i].score != scored[j].score {
			return scored[i].score > scored[j].score
		}

		pi := !scored[i].server.PinnedAt.IsZero()
		pj := !scored[j].server.PinnedAt.IsZero()
		if pi != pj {
			return pi
		}
		if pi && pj && !scored[i].server.PinnedAt.Equal(scored[j].server.PinnedAt) {
			return scored[i].server.PinnedAt.After(scored[j].server.PinnedAt)
		}

		return strings.ToLower(scored[i].server.Alias) < strings.ToLower(scored[j].server.Alias)
	})

	ranked := make([]domain.Server, 0, len(scored))
	for _, entry := range scored {
		ranked = append(ranked, entry.server)
	}

	return ranked
}

func computeServerScore(server domain.Server, query string) int {
	bestScore := 0
	consider := func(candidate string) {
		if candidate == "" {
			return
		}
		if score := fuzzyScore(query, candidate); score > bestScore {
			bestScore = score
		}
	}

	consider(server.Alias)
	consider(server.Host)
	consider(server.User)
	for _, alias := range server.Aliases {
		consider(alias)
	}
	for _, tag := range server.Tags {
		consider(tag)
	}

	return bestScore
}

// fuzzyScore computes a subsequence score for query against value.
// It returns 0 when the query is not a case-insensitive subsequence.
func fuzzyScore(query, value string) int {
	if query == "" || value == "" {
		return 0
	}

	queryRunes := []rune(query)
	queryLower := []rune(strings.ToLower(query))
	valueRunes := []rune(value)
	valueLower := []rune(strings.ToLower(value))

	positions := make([]int, 0, len(queryLower))
	searchStart := 0
	for _, queryRune := range queryLower {
		matchIndex := -1
		for index := searchStart; index < len(valueLower); index++ {
			if valueLower[index] == queryRune {
				matchIndex = index
				positions = append(positions, index)
				searchStart = index + 1
				break
			}
		}
		if matchIndex == -1 {
			return 0
		}
	}

	score := len(positions)
	startIndex := positions[0]
	if startIndex < 20 {
		score += 20 - startIndex
	}

	gapPenalty := 0
	for index := 1; index < len(positions); index++ {
		if positions[index] == positions[index-1]+1 {
			score += 5
			continue
		}
		gapPenalty += positions[index] - positions[index-1] - 1
	}
	if gapPenalty > 15 {
		gapPenalty = 15
	}
	score -= gapPenalty

	for index, position := range positions {
		var previousRune rune
		if position > 0 {
			previousRune = valueRunes[position-1]
		}
		currentRune := valueRunes[position]

		if isWordBoundary(previousRune, currentRune, position) {
			if position == 0 {
				score += 8
			} else {
				score += 6
			}
		}

		if index < len(queryRunes) && queryRunes[index] == currentRune {
			score++
		}
	}

	if score < 1 {
		return 1
	}
	return score
}

func isWordBoundary(previousRune, currentRune rune, index int) bool {
	if index == 0 {
		return true
	}
	if previousRune == '-' || previousRune == '_' || previousRune == '.' || previousRune == '/' || unicode.IsSpace(previousRune) {
		return true
	}
	return unicode.IsLower(previousRune) && unicode.IsUpper(currentRune)
}

// validateServer performs core validation of server fields.
func validateServer(srv domain.Server) error {
	if strings.TrimSpace(srv.Alias) == "" {
		return fmt.Errorf("alias is required")
	}
	if strings.HasPrefix(srv.Alias, "-") {
		return fmt.Errorf("alias must not start with a hyphen")
	}
	if !aliasPattern.MatchString(srv.Alias) {
		return fmt.Errorf("alias may contain letters, digits, dot, dash, underscore")
	}
	if err := validateServerHostName(srv.Host); err != nil {
		return err
	}
	if srv.Port != 0 && (srv.Port < 1 || srv.Port > 65535) {
		return fmt.Errorf("port must be a number between 1 and 65535")
	}
	return nil
}

func validateServerHostName(host string) error {
	if host == "" {
		return nil
	}
	for _, r := range host {
		if unicode.IsSpace(r) || unicode.IsControl(r) {
			return fmt.Errorf("host must not contain whitespace or control characters")
		}
	}
	if _, err := netip.ParseAddr(host); err == nil {
		return nil
	}
	if !hostPattern.MatchString(host) {
		return fmt.Errorf("host contains invalid characters")
	}
	trimmed := strings.TrimSuffix(host, ".")
	if trimmed == "" || strings.HasPrefix(trimmed, ".") || strings.HasSuffix(trimmed, ".") {
		return fmt.Errorf("host must not start with a dot or end with multiple dots")
	}
	for _, lbl := range strings.Split(trimmed, ".") {
		if lbl == "" {
			return fmt.Errorf("host must not contain empty labels")
		}
		if strings.HasPrefix(lbl, "-") || strings.HasSuffix(lbl, "-") {
			return fmt.Errorf("hostname labels must not start or end with a hyphen")
		}
	}
	return nil
}

// UpdateServer updates an existing server with new details.
func (s *serverService) UpdateServer(server domain.Server, newServer domain.Server) error {
	if err := validateServer(newServer); err != nil {
		s.logger.Warnw("validation failed on update", "error", err, "server", newServer)
		return err
	}
	err := s.serverRepository.UpdateServer(server, newServer)
	if err != nil {
		s.logger.Errorw("failed to update server", "error", err, "server", server)
	}
	return err
}

// AddServer adds a new server to the repository.
func (s *serverService) AddServer(server domain.Server) error {
	if err := validateServer(server); err != nil {
		s.logger.Warnw("validation failed on add", "error", err, "server", server)
		return err
	}
	err := s.serverRepository.AddServer(server)
	if err != nil {
		s.logger.Errorw("failed to add server", "error", err, "server", server)
	}
	return err
}

// DeleteServer removes a server from the repository.
func (s *serverService) DeleteServer(server domain.Server) error {
	err := s.serverRepository.DeleteServer(server)
	if err != nil {
		s.logger.Errorw("failed to delete server", "error", err, "server", server)
	}
	return err
}

// SetPinned sets or clears a pin timestamp for the server alias.
func (s *serverService) SetPinned(alias string, pinned bool) error {
	err := s.serverRepository.SetPinned(alias, pinned)
	if err != nil {
		s.logger.Errorw("failed to set pin state", "error", err, "alias", alias, "pinned", pinned)
	}
	return err
}

// UpdateTags persists tags without changing SSH configuration or connection statistics.
func (s *serverService) UpdateTags(server domain.Server, tags []string) error {
	err := s.serverRepository.UpdateTags(server, tags)
	if err != nil {
		s.logger.Errorw("failed to update tags", "error", err, "alias", server.Alias)
	}
	return err
}

func shouldRecordSSH(err error) bool {
	if err == nil {
		return true
	}
	var exitErr *exec.ExitError
	return errors.As(err, &exitErr) && exitErr.ExitCode() != 255
}

// SSH starts an interactive SSH session to the given alias using the system's ssh client.
func (s *serverService) SSH(alias string) error {
	return s.SSHWithArgs(alias, nil)
}

// SFTP starts an interactive session using the selected root configuration.
func (s *serverService) SFTP(alias string) error {
	s.logger.Infow("sftp start", "alias", alias)
	cmd := s.sftpCommand("-F", s.serverRepository.GetConfigFile(), "--", alias)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		s.logger.Errorw("sftp command failed", "alias", alias, "error", err)
		return err
	}
	s.logger.Infow("sftp end", "alias", alias)
	return nil
}

// SSHWithArgs runs system ssh with provided extra args (e.g., -L/-R/-D) for the given alias.
func (s *serverService) SSHWithArgs(alias string, extraArgs []string) error {
	s.logger.Infow("ssh start", "alias", alias, "args", extraArgs)
	args := make([]string, 0, len(extraArgs)+4)
	args = append(args, extraArgs...)
	args = append(args, "-F", s.serverRepository.GetConfigFile(), "--", alias)
	// #nosec G204 -- lazyssh intentionally delegates to the user's local ssh client.
	cmd := s.sshCommand(args...)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr

	err := cmd.Run()
	if shouldRecordSSH(err) {
		if recErr := s.serverRepository.RecordSSH(alias); recErr != nil {
			s.logger.Errorw("failed to record ssh metadata", "alias", alias, "error", recErr)
		}
	}
	if err != nil {
		s.logger.Errorw("ssh command failed", "alias", alias, "error", err)
		return err
	}
	s.logger.Infow("ssh end", "alias", alias)
	return nil
}

type limitedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
	max int
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	remaining := b.max - b.buf.Len()
	if remaining > 0 {
		if len(p) > remaining {
			b.buf.Write(p[:remaining])
		} else {
			b.buf.Write(p)
		}
	}
	return len(p), nil
}

func (b *limitedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return strings.TrimSpace(b.buf.String())
}

// StartForward starts ssh port forwarding in the background and tracks the process.
func (s *serverService) StartForward(alias string, extraArgs []string) (int, error) {
	args := make([]string, 0, len(extraArgs)+8)
	args = append(args, "-o", "BatchMode=yes", "-o", "ExitOnForwardFailure=yes")
	args = append(args, extraArgs...)
	args = append(args, "-F", s.serverRepository.GetConfigFile(), "-N", "--", alias)

	// #nosec G204 -- arguments are passed directly to the system OpenSSH client.
	cmd := s.sshCommand(args...)
	// Stdin/Stdout left nil so os/exec connects them to os.DevNull.
	stderrBuf := &limitedBuffer{max: forwardStderrLimit}
	cmd.Stderr = stderrBuf
	// Set SysProcAttr in an OS-specific way (see sysprocattr_* files).
	sysProcAttr := &syscall.SysProcAttr{}
	setDetach(sysProcAttr)
	cmd.SysProcAttr = sysProcAttr

	if err := cmd.Start(); err != nil {
		return 0, fmt.Errorf("failed to start ssh: %w", err)
	}

	proc := cmd.Process
	if proc == nil {
		return 0, fmt.Errorf("process is nil after start")
	}
	pid := proc.Pid

	// Track process
	s.fwMu.Lock()
	s.forwards[alias] = append(s.forwards[alias], proc)
	s.fwMu.Unlock()

	// Cleanup on exit and report immediate startup failure.
	done := make(chan error, 1)
	go func(a string, c *exec.Cmd, buf *limitedBuffer) {
		waitErr := c.Wait()
		s.removeForwardProcess(a, pid)
		if waitErr != nil {
			if msg := buf.String(); msg != "" {
				s.logger.Warnw("ssh port forward exited", "alias", a, "pid", pid, "error", waitErr, "stderr", msg)
			} else {
				s.logger.Warnw("ssh port forward exited", "alias", a, "pid", pid, "error", waitErr)
			}
		}
		done <- waitErr
	}(alias, cmd, stderrBuf)

	timer := time.NewTimer(forwardStartupCheckWait)
	defer timer.Stop()

	select {
	case waitErr := <-done:
		msg := stderrBuf.String()
		switch {
		case msg != "" && waitErr != nil:
			return 0, fmt.Errorf("ssh forward failed: %s (%w)", msg, waitErr)
		case msg != "":
			return 0, fmt.Errorf("ssh forward exited immediately: %s", msg)
		case waitErr != nil:
			return 0, fmt.Errorf("ssh forward failed: %w", waitErr)
		default:
			return 0, fmt.Errorf("ssh forward exited immediately")
		}
	case <-timer.C:
		return pid, nil
	}
}

func (s *serverService) removeForwardProcess(alias string, pid int) {
	s.fwMu.Lock()
	defer s.fwMu.Unlock()

	procs := s.forwards[alias]
	if len(procs) == 0 {
		return
	}

	filtered := make([]*os.Process, 0, len(procs))
	for _, p := range procs {
		if p != nil && p.Pid != pid {
			filtered = append(filtered, p)
		}
	}

	if len(filtered) == 0 {
		delete(s.forwards, alias)
	} else {
		s.forwards[alias] = filtered
	}
}

func isProcessAlreadyDone(err error) bool {
	return errors.Is(err, os.ErrProcessDone) || errors.Is(err, syscall.ESRCH)
}

// StopForwarding kills all active forward processes for the alias.
func (s *serverService) StopForwarding(alias string) error {
	s.fwMu.Lock()
	procs := s.forwards[alias]
	delete(s.forwards, alias)
	s.fwMu.Unlock()

	if len(procs) == 0 {
		return nil
	}

	var errs []error
	for _, p := range procs {
		if p == nil {
			continue
		}
		if err := p.Signal(syscall.SIGTERM); err != nil && !isProcessAlreadyDone(err) {
			// If SIGTERM fails (e.g. unsupported on Windows), fall back to Kill.
			if killErr := p.Kill(); killErr != nil && !isProcessAlreadyDone(killErr) {
				errs = append(errs, fmt.Errorf("failed to kill pid %d: %w", p.Pid, killErr))
			}
		}
	}

	if len(errs) > 0 {
		return fmt.Errorf("errors stopping forwards: %v", errs)
	}
	return nil
}

// IsForwarding reports whether there is at least one active forward for alias.
func (s *serverService) IsForwarding(alias string) bool {
	s.fwMu.Lock()
	defer s.fwMu.Unlock()
	return len(s.forwards[alias]) > 0
}

// IsReadOnly reports whether SSH config mutations are disabled.
func (s *serverService) IsReadOnly() bool {
	return s.serverRepository.IsReadOnly()
}

func (s *serverService) GetConfigFile() string {
	return s.serverRepository.GetConfigFile()
}

// Ping checks if the server is reachable on its SSH port.
func (s *serverService) Ping(server domain.Server) (bool, time.Duration, error) {
	ctx, cancel := context.WithTimeout(context.Background(), pingResolveTimeout)
	defer cancel()

	resolveArgs := []string{"-G", "-F", s.serverRepository.GetConfigFile(), "--", server.Alias}
	cmd := s.sshCommandContext(ctx, resolveArgs...)

	host, port, ok := resolveSSHDestination(cmd)
	if !ok {
		host = strings.TrimSpace(server.Host)
		if host == "" {
			host = server.Alias
		}
		if server.Port > 0 {
			port = server.Port
		} else {
			port = 22
		}
	}
	addr := net.JoinHostPort(host, fmt.Sprintf("%d", port))

	start := time.Now()
	dialer := net.Dialer{Timeout: 3 * time.Second}
	conn, err := dialer.Dial("tcp", addr)
	if err != nil {
		return false, time.Since(start), err
	}
	_ = conn.Close()
	return true, time.Since(start), nil
}

// resolveSSHDestination extracts HostName and Port from the configured ssh -G command.
// Returns host, port, ok where ok=false if resolution failed.
func resolveSSHDestination(cmd *exec.Cmd) (string, int, bool) {
	out, err := cmd.Output()
	if err != nil {
		return "", 0, false
	}
	host := ""
	port := 0
	scanner := bufio.NewScanner(strings.NewReader(string(out)))
	for scanner.Scan() {
		line := scanner.Text()
		if strings.HasPrefix(line, "hostname ") {
			parts := strings.Fields(line)
			if len(parts) >= 2 {
				host = parts[1]
			}
		}
		if strings.HasPrefix(line, "port ") {
			parts := strings.Fields(line)
			if len(parts) >= 2 {
				if p, err := strconv.Atoi(parts[1]); err == nil {
					port = p
				}
			}
		}
	}
	if host == "" || port < 1 || port > 65535 || scanner.Err() != nil {
		return "", 0, false
	}
	return host, port, true
}
