package app

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo/ui"

	"mte/internal/gitview"
)

const (
	outputChannelApp = "app"
	outputChannelGit = "git"

	outputMaxEntries = 1000
)

type outputLevel int

const (
	outputLevelInfo outputLevel = iota
	outputLevelWarning
	outputLevelError
)

func (l outputLevel) tag() string {
	switch l {
	case outputLevelWarning:
		return "[warning]"
	case outputLevelError:
		return "[error]"
	default:
		return "[info]"
	}
}

type outputChannelKind int

const (
	outputKindGeneral outputChannelKind = iota
	outputKindLSP
)

type outputEntry struct {
	id      uint64
	at      time.Time
	level   outputLevel
	message string
}

func (e outputEntry) format() string {
	return fmt.Sprintf("%s %s %s", e.at.Format("2006-01-02 15:04:05.000"), e.level.tag(), e.message)
}

type outputChannelMeta struct {
	id      string
	name    string
	kind    outputChannelKind
	lspKey  lspServerKey
	lspName string
	lspRoot string
}

type outputChannel struct {
	meta    outputChannelMeta
	entries []outputEntry
}

type outputChannelSnapshot struct {
	meta    outputChannelMeta
	entries []outputEntry
}

// outputManager stores named output channels (MTE, Git, LSP servers, etc.)
// for the bottom Output panel. Channel state is safe to append from background
// goroutines; UI updates are coalesced onto the UI thread via bind/post.
type outputManager struct {
	revision     *ui.Signal[int]
	selected     *ui.Signal[string]
	filter       *ui.Signal[string]
	scrollLocked *ui.Signal[bool]
	scroll       *ui.ScrollState

	mu          sync.RWMutex
	channels    []*outputChannel
	byID        map[string]*outputChannel
	nextEntryID uint64

	postMu      sync.RWMutex
	uiCtx       *ui.Context
	postFunc    func(func())
	bumpPending atomic.Bool
}

func newOutputManager() *outputManager {
	m := &outputManager{
		revision:     ui.NewSignal(0),
		selected:     ui.NewSignal(outputChannelApp),
		filter:       ui.NewSignal(""),
		scrollLocked: ui.NewSignal(false),
		scroll:       ui.NewScrollState(),
		byID:         make(map[string]*outputChannel),
	}
	m.registerLocked(outputChannelMeta{id: outputChannelApp, name: "MTE", kind: outputKindGeneral})
	m.registerLocked(outputChannelMeta{id: outputChannelGit, name: "Git", kind: outputKindGeneral})
	return m
}

func (m *outputManager) bind(c *ui.Context) {
	m.postMu.Lock()
	m.uiCtx = c
	m.postMu.Unlock()
}

func (m *outputManager) bump() {
	m.revision.Update(func(n int) int { return n + 1 })
}

func (m *outputManager) notifyAsync() {
	if !m.bumpPending.CompareAndSwap(false, true) {
		return
	}
	m.postMu.RLock()
	postFn := m.postFunc
	c := m.uiCtx
	m.postMu.RUnlock()
	run := func() {
		m.bumpPending.Store(false)
		m.bump()
	}
	if postFn != nil {
		postFn(run)
		return
	}
	if c != nil {
		c.Post(run)
		return
	}
	// No bound UI context yet (e.g. startup before view mounts or headless test).
	m.bumpPending.Store(false)
}

func (m *outputManager) registerLocked(meta outputChannelMeta) *outputChannel {
	if ch, ok := m.byID[meta.id]; ok {
		if meta.name != "" {
			ch.meta.name = meta.name
		}
		if meta.kind == outputKindLSP {
			ch.meta.lspKey = meta.lspKey
			ch.meta.lspName = meta.lspName
			ch.meta.lspRoot = meta.lspRoot
		}
		return ch
	}
	ch := &outputChannel{meta: meta}
	m.channels = append(m.channels, ch)
	m.byID[meta.id] = ch
	return ch
}

// ensureChannel creates or updates an output channel from the UI thread.
func (m *outputManager) ensureChannel(meta outputChannelMeta) {
	m.mu.Lock()
	_, existed := m.byID[meta.id]
	m.registerLocked(meta)
	m.mu.Unlock()
	if !existed {
		m.bump()
	}
}

func (m *outputManager) appendLocked(channelID string, level outputLevel, text string) bool {
	text = strings.TrimRight(text, "\r\n")
	if text == "" {
		return false
	}
	ch, ok := m.byID[channelID]
	if !ok {
		ch = m.registerLocked(outputChannelMeta{id: channelID, name: channelID, kind: outputKindGeneral})
	}
	now := time.Now()
	for line := range strings.SplitSeq(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		line = strings.TrimRight(line, "\r")
		if line == "" {
			continue
		}
		m.nextEntryID++
		entry := outputEntry{
			id:      m.nextEntryID,
			at:      now,
			level:   level,
			message: line,
		}
		if len(ch.entries) >= outputMaxEntries {
			copy(ch.entries, ch.entries[1:])
			ch.entries[len(ch.entries)-1] = entry
		} else {
			ch.entries = append(ch.entries, entry)
		}
	}
	return true
}

// log appends to channelID from the UI thread and updates signals immediately.
func (m *outputManager) log(channelID string, level outputLevel, message string) {
	m.mu.Lock()
	changed := m.appendLocked(channelID, level, message)
	m.mu.Unlock()
	if changed {
		m.bump()
	}
}

// logBackground appends to channelID safely from any goroutine and schedules
// a coalesced UI update.
func (m *outputManager) logBackground(channelID string, level outputLevel, message string) {
	m.mu.Lock()
	changed := m.appendLocked(channelID, level, message)
	m.mu.Unlock()
	if changed {
		m.notifyAsync()
	}
}

func (m *outputManager) clearChannel(channelID string) {
	m.mu.Lock()
	ch, ok := m.byID[channelID]
	changed := ok && len(ch.entries) > 0
	if changed {
		ch.entries = nil
	}
	m.mu.Unlock()
	if changed {
		m.bump()
	}
}

func (m *outputManager) selectChannel(channelID string) {
	if channelID == "" {
		return
	}
	m.mu.RLock()
	_, ok := m.byID[channelID]
	m.mu.RUnlock()
	if ok {
		m.selected.Set(channelID)
	}
}

// resetWorkspace removes workspace-scoped LSP channels and clears Git logs when
// switching workspaces, keeping selection on a valid channel.
func (m *outputManager) resetWorkspace() {
	m.mu.Lock()
	kept := make([]*outputChannel, 0, len(m.channels))
	for _, ch := range m.channels {
		if ch.meta.kind == outputKindLSP {
			delete(m.byID, ch.meta.id)
			continue
		}
		if ch.meta.id == outputChannelGit {
			ch.entries = nil
		}
		kept = append(kept, ch)
	}
	m.channels = kept
	curID := m.selected.Peek()
	_, exists := m.byID[curID]
	m.mu.Unlock()
	if !exists {
		m.selected.Set(outputChannelApp)
	}
	m.bump()
}

// channelsSnapshot returns channels ordered as built-in/general channels first
// (in registration order) followed by LSP channels sorted by display name.
func (m *outputManager) channelsSnapshot() []outputChannelMeta {
	m.mu.RLock()
	defer m.mu.RUnlock()

	var general, lspChs []outputChannelMeta
	lspNameCount := make(map[string]int)
	for _, ch := range m.channels {
		if ch.meta.kind == outputKindLSP {
			lspNameCount[ch.meta.lspName]++
		}
	}
	for _, ch := range m.channels {
		meta := ch.meta
		if meta.kind == outputKindLSP {
			if lspNameCount[meta.lspName] > 1 && meta.lspRoot != "" {
				meta.name = fmt.Sprintf("%s (%s)", meta.lspName, filepath.Base(meta.lspRoot))
			}
			lspChs = append(lspChs, meta)
		} else {
			general = append(general, meta)
		}
	}
	slices.SortFunc(lspChs, func(a, b outputChannelMeta) int {
		if c := strings.Compare(strings.ToLower(a.name), strings.ToLower(b.name)); c != 0 {
			return c
		}
		return strings.Compare(a.id, b.id)
	})
	return append(general, lspChs...)
}

func (m *outputManager) activeChannelSnapshot(selectedID string) outputChannelSnapshot {
	channels := m.channelsSnapshot()
	if len(channels) == 0 {
		return outputChannelSnapshot{}
	}
	chosen := channels[0]
	for _, meta := range channels {
		if meta.id == selectedID {
			chosen = meta
			break
		}
	}
	m.mu.RLock()
	ch := m.byID[chosen.id]
	var entries []outputEntry
	if ch != nil && len(ch.entries) > 0 {
		entries = slices.Clone(ch.entries)
	}
	m.mu.RUnlock()
	return outputChannelSnapshot{
		meta:    chosen,
		entries: entries,
	}
}

func (m *outputManager) findLSPChannel(name string) string {
	channels := m.channelsSnapshot()
	if name != "" {
		for _, ch := range channels {
			if ch.kind == outputKindLSP && (ch.lspName == name || ch.name == name || ch.id == name) {
				return ch.id
			}
		}
	}
	for _, ch := range channels {
		if ch.kind == outputKindLSP {
			return ch.id
		}
	}
	return ""
}

func lspOutputChannelMeta(spec *resolvedLSPServer) outputChannelMeta {
	if spec == nil {
		return outputChannelMeta{}
	}
	root := cmp.Or(spec.root, spec.key.root)
	return outputChannelMeta{
		id:      "lsp:" + spec.name + "|" + root,
		name:    spec.name,
		kind:    outputKindLSP,
		lspKey:  spec.key,
		lspName: spec.name,
		lspRoot: root,
	}
}

type outputFilterQuery struct {
	includes []string
	excludes []string
}

func parseOutputFilter(raw string) outputFilterQuery {
	var q outputFilterQuery
	if strings.TrimSpace(raw) == "" {
		return q
	}
	normalized := strings.NewReplacer("、", ",", "，", ",").Replace(raw)
	for part := range strings.SplitSeq(normalized, ",") {
		term := strings.TrimSpace(part)
		if term == "" {
			continue
		}
		if rest, neg := strings.CutPrefix(term, "!"); neg {
			rest = strings.TrimSpace(rest)
			if rest != "" {
				q.excludes = append(q.excludes, strings.ToLower(rest))
			}
			continue
		}
		q.includes = append(q.includes, strings.ToLower(term))
	}
	return q
}

func (q outputFilterQuery) empty() bool {
	return len(q.includes) == 0 && len(q.excludes) == 0
}

func (q outputFilterQuery) match(line string) bool {
	if q.empty() {
		return true
	}
	lower := strings.ToLower(line)
	for _, ex := range q.excludes {
		if strings.Contains(lower, ex) {
			return false
		}
	}
	if len(q.includes) == 0 {
		return true
	}
	for _, inc := range q.includes {
		if strings.Contains(lower, inc) {
			return true
		}
	}
	return false
}

func filterOutputEntries(entries []outputEntry, rawFilter string) []outputEntry {
	q := parseOutputFilter(rawFilter)
	if q.empty() {
		return entries
	}
	out := make([]outputEntry, 0, len(entries))
	for _, entry := range entries {
		if q.match(entry.format()) {
			out = append(out, entry)
		}
	}
	return out
}

func (a *app) toggleOutputPanel() {
	if ui.Untrack(func() bool { return a.isViewVisible(viewOutput) }) {
		a.hideViewContainer(viewOutput)
		return
	}
	a.revealView(viewOutput)
}

func (a *app) showOutputChannel(channelID string) {
	if channelID != "" {
		a.output.selectChannel(channelID)
	}
	a.showBottomTab(bottomTabOutput)
}

func (a *app) showLSPOutputPanel(serverName string) {
	if serverName == "" {
		if st := a.lsp.statusFor(a, a.current()); st.server != nil {
			serverName = lspOutputChannelMeta(st.server.spec).id
		}
	}
	if id := a.output.findLSPChannel(serverName); id != "" {
		a.output.selectChannel(id)
	}
	a.showBottomTab(bottomTabOutput)
}

func (a *app) gitContext(ctx context.Context) context.Context {
	if a == nil || a.output == nil {
		return ctx
	}
	return gitview.WithObserver(ctx, func(ev gitview.CommandLog) {
		level := outputLevelInfo
		msg := ev.FormatCommand()
		if ev.Err != nil {
			// Ignore canceled background refreshes.
			if ctx.Err() != nil {
				return
			}
			if !isBenignGitProbeError(ev.Args, ev.Err) {
				level = outputLevelError
				if detail := firstLineSummary(ev.Err.Error()); detail != "" {
					msg += " — " + detail
				}
			}
		}
		a.output.logBackground(outputChannelGit, level, msg)
	})
}

func isBenignGitProbeError(args []string, err error) bool {
	var exit *exec.ExitError
	if !errors.As(err, &exit) {
		return false
	}
	code := exit.ExitCode()
	for _, arg := range args {
		if strings.HasPrefix(arg, "-") {
			continue
		}
		switch arg {
		case "rev-parse":
			return code == 1 || code == 128
		case "config", "describe", "check-ref-format", "check-ignore":
			return code == 1
		default:
			return false
		}
	}
	return false
}
