package app

import (
	"log"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"

	"mte/internal/settings"
)

type notificationSeverity string

const (
	notificationInfo    notificationSeverity = "info"
	notificationWarning notificationSeverity = "warning"
	notificationError   notificationSeverity = "error"
	notificationSuccess notificationSeverity = "success"
)

const (
	notificationMaxItems       = 100
	notificationMaxToasts      = 3
	notificationInfoTimeout    = 5 * time.Second
	notificationWarningTimeout = 8 * time.Second
	notificationErrorTimeout   = 12 * time.Second
	notificationActionTimeout  = 15 * time.Second
)

// notificationAction describes an interactive button on a notification.
type notificationAction struct {
	Label    string
	Primary  bool
	KeepOpen bool
	Run      func()
}

// notificationRequest is the input payload accepted by the notification service.
type notificationRequest struct {
	ID            string
	Severity      notificationSeverity
	Title         string
	Description   string
	Source        string
	Actions       []notificationAction
	ManageActions []notificationAction
	Timeout       time.Duration // 0 uses a severity-based default; < 0 keeps toast open until dismissed.
	Silent        bool          // Adds to Notification Center without popping a toast.
	OnClose       func()
}

type notificationItem struct {
	id            string
	severity      notificationSeverity
	title         string
	description   string
	source        string
	actions       []notificationAction
	manageActions []notificationAction
	onClose       func()
	createdAt     time.Time

	unread       bool
	expanded     *ui.Signal[bool]
	toastVisible bool
	toastLeft    time.Duration
	toastSince   time.Time
	toastCancel  func()
	toastFocused bool
}

func (it *notificationItem) canExpand() bool {
	if it == nil {
		return false
	}
	return it.description != "" || it.source != "" || len(it.actions) > 0 ||
		utf8.RuneCountInString(it.title) > 58 || strings.Contains(it.title, "\n")
}

// canToggleExpand reports whether the notification shows an expand/collapse
// chevron. Matching VS Code, notifications with action buttons stay expanded
// without a chevron, while long or attributed notifications without actions
// can be toggled between single-line and expanded views.
func (it *notificationItem) canToggleExpand() bool {
	if it == nil || len(it.actions) > 0 {
		return false
	}
	return it.canExpand()
}

func (it *notificationItem) copyText() string {
	if it == nil {
		return ""
	}
	if it.description == "" {
		return it.title
	}
	if it.title == "" {
		return it.description
	}
	return it.title + "\n" + it.description
}

func (it *notificationItem) cancelTimer() {
	if it.toastCancel != nil {
		it.toastCancel()
		it.toastCancel = nil
	}
}

// notificationService abstracts workbench notifications in the VS Code model:
// transient toast popups above the bottom-right status bar, a persistent
// Notification Center toggled from the status bar bell, unread tracking,
// global and per-source Do Not Disturb mode, and multi-action notifications.
type notificationService struct {
	items           *ui.Signal[[]*notificationItem]
	toasts          *ui.Signal[[]*notificationItem]
	centerOpen      *ui.Signal[bool]
	centerHost      *ui.Signal[*auxWindow]
	toastHost       *ui.Signal[*auxWindow]
	unreadCount     *ui.Signal[int]
	doNotDisturb    *ui.Signal[bool]
	silencedSources *ui.Signal[map[string]bool]
	selectedID      *ui.Signal[string]

	store          settings.Store
	pendingSave    chan struct{}
	onStateChange  func(settings.NotificationState)
	ctx            *ui.Context
	nextID         int
	hoveringToasts bool
}

func newNotificationService() *notificationService {
	return newNotificationServiceWithStore(settings.Store{})
}

func newNotificationServiceWithStore(store settings.Store) *notificationService {
	baseStore := store.Base()
	initial, err := baseStore.LoadNotificationState()
	if err != nil {
		log.Printf("notifications state load: %v", err)
	}
	return &notificationService{
		store:           baseStore,
		items:           ui.NewSignalFunc[[]*notificationItem](nil, nil),
		toasts:          ui.NewSignalFunc[[]*notificationItem](nil, nil),
		centerOpen:      ui.NewSignal(false),
		centerHost:      ui.NewSignal[*auxWindow](nil),
		toastHost:       ui.NewSignal[*auxWindow](nil),
		unreadCount:     ui.NewSignal(0),
		doNotDisturb:    ui.NewSignal(initial.DoNotDisturb),
		silencedSources: ui.NewSignalFunc(initial.SilencedMap(), nil),
		selectedID:      ui.NewSignal(""),
	}
}

func (s *notificationService) stateSnapshot() settings.NotificationState {
	silenced := s.silencedSources.Peek()
	sources := make([]string, 0, len(silenced))
	for src, on := range silenced {
		if on && strings.TrimSpace(src) != "" {
			sources = append(sources, src)
		}
	}
	slices.Sort(sources)
	return settings.NotificationState{
		Version:         1,
		DoNotDisturb:    s.doNotDisturb.Peek(),
		SilencedSources: sources,
	}
}

func (s *notificationService) persistState() {
	if s == nil {
		return
	}
	snapshot := s.stateSnapshot()
	if s.onStateChange != nil {
		s.onStateChange(snapshot.Clone())
	}
	if s.store.Dir == "" {
		return
	}
	prev := s.pendingSave
	done := make(chan struct{})
	s.pendingSave = done
	store := s.store
	go func() {
		defer close(done)
		if prev != nil {
			<-prev
		}
		if err := store.SaveNotificationState(snapshot); err != nil {
			log.Printf("notifications state save: %v", err)
		}
	}()
}

func (s *notificationService) waitSave() {
	if s == nil || s.pendingSave == nil {
		return
	}
	<-s.pendingSave
	s.pendingSave = nil
}

func (s *notificationService) applyRemoteState(st settings.NotificationState) {
	if s == nil {
		return
	}
	s.doNotDisturb.Set(st.DoNotDisturb)
	silenced := st.SilencedMap()
	s.silencedSources.Set(silenced)
	for src := range silenced {
		s.hideToastsBySource(src)
	}
}

func (s *notificationService) bind(c *ui.Context) {
	if s == nil {
		return
	}
	if c == nil {
		s.cancelAllTimers()
		s.ctx = nil
		return
	}
	s.ctx = c
	s.syncTimers()
}

func (s *notificationService) dispose() {
	if s == nil {
		return
	}
	s.cancelAllTimers()
	s.ctx = nil
}

func (s *notificationService) now() time.Time {
	if s != nil && s.ctx != nil {
		return s.ctx.Now()
	}
	return time.Now()
}

func normalizeSeverity(sev notificationSeverity) notificationSeverity {
	switch sev {
	case notificationError, notificationWarning, notificationSuccess, notificationInfo:
		return sev
	default:
		return notificationInfo
	}
}

func defaultNotificationTimeout(req notificationRequest) time.Duration {
	if req.Timeout != 0 {
		return req.Timeout
	}
	if len(req.Actions) > 0 {
		return notificationActionTimeout
	}
	switch req.Severity {
	case notificationError:
		return notificationErrorTimeout
	case notificationWarning:
		return notificationWarningTimeout
	default:
		return notificationInfoTimeout
	}
}

func (s *notificationService) isSourceSilenced(source string) bool {
	if s == nil || source == "" {
		return false
	}
	return s.silencedSources.Peek()[source]
}

func (s *notificationService) isSourceSilencedReactive(source string) bool {
	if s == nil || source == "" {
		return false
	}
	return s.silencedSources.Get()[source]
}

func (s *notificationService) shouldPopupToast(req notificationRequest) bool {
	if req.Silent || s.centerOpen.Peek() {
		return false
	}
	// Silencing a specific source suppresses all toast popups from that source
	// while still keeping its notifications in the Notification Center.
	if req.Source != "" && s.isSourceSilenced(req.Source) {
		return false
	}
	// Match VS Code global Do Not Disturb semantics: suppress non-error toasts
	// while still allowing error notifications to pop up.
	if s.doNotDisturb.Peek() && req.Severity != notificationError {
		return false
	}
	return true
}

// notify publishes or updates a notification and returns its stable ID.
func (s *notificationService) notify(req notificationRequest) string {
	if s == nil {
		return ""
	}
	req.Title = strings.TrimSpace(req.Title)
	req.Description = strings.TrimSpace(req.Description)
	if req.Title == "" {
		if req.Description == "" {
			return ""
		}
		req.Title = req.Description
		req.Description = ""
	}
	req.Severity = normalizeSeverity(req.Severity)
	if req.ID == "" {
		s.nextID++
		req.ID = "notif-" + strconv.Itoa(s.nextID)
	}
	actions := normalizeNotificationActions(req.Actions)
	manage := slices.Clone(req.ManageActions)

	expandedDefault := len(actions) > 0 || req.Description != ""
	item := &notificationItem{
		id:            req.ID,
		severity:      req.Severity,
		title:         req.Title,
		description:   req.Description,
		source:        strings.TrimSpace(req.Source),
		actions:       actions,
		manageActions: manage,
		onClose:       req.OnClose,
		createdAt:     s.now(),
		unread:        !s.centerOpen.Peek(),
		expanded:      ui.NewSignal(expandedDefault),
	}

	items := slices.Clone(s.items.Peek())
	if i := slices.IndexFunc(items, func(o *notificationItem) bool { return o.id == item.id }); i >= 0 {
		old := items[i]
		old.cancelTimer()
		items = slices.Delete(items, i, i+1)
	}
	// Newest notification appears at the top of the Notification Center.
	items = append([]*notificationItem{item}, items...)
	if len(items) > notificationMaxItems {
		for _, dropped := range items[notificationMaxItems:] {
			dropped.cancelTimer()
		}
		items = items[:notificationMaxItems]
	}
	s.items.Set(items)

	// Update active toast stack (oldest on top, newest at bottom, capped at 3).
	toasts := slices.Clone(s.toasts.Peek())
	if i := slices.IndexFunc(toasts, func(o *notificationItem) bool { return o.id == item.id }); i >= 0 {
		toasts[i].cancelTimer()
		toasts = slices.Delete(toasts, i, i+1)
	}
	if s.shouldPopupToast(req) {
		item.toastVisible = true
		item.toastLeft = defaultNotificationTimeout(req)
		toasts = append(toasts, item)
		for len(toasts) > notificationMaxToasts {
			evicted := toasts[0]
			evicted.cancelTimer()
			evicted.toastVisible = false
			toasts = toasts[1:]
		}
	}
	s.toasts.Set(toasts)
	s.recomputeUnread(items)
	if s.centerOpen.Peek() && s.selectedID.Peek() != "" {
		s.selectedID.Set(item.id)
	}
	s.syncTimers()

	if s.ctx != nil && !req.Silent {
		say := item.title
		if item.description != "" {
			say += ". " + item.description
		}
		s.ctx.Announce(say)
	}
	return item.id
}

func normalizeNotificationActions(in []notificationAction) []notificationAction {
	if len(in) == 0 {
		return nil
	}
	out := make([]notificationAction, 0, len(in))
	hasPrimary := false
	for _, a := range in {
		if strings.TrimSpace(a.Label) == "" {
			continue
		}
		if a.Primary {
			hasPrimary = true
		}
		out = append(out, a)
	}
	if len(out) == 0 {
		return nil
	}
	if !hasPrimary {
		out[0].Primary = true
	}
	return out
}

// hideToast removes an item from the transient toast stack while keeping it
// stored in the Notification Center.
func (s *notificationService) hideToast(id string) {
	if s == nil || id == "" {
		return
	}
	toasts := s.toasts.Peek()
	i := slices.IndexFunc(toasts, func(it *notificationItem) bool { return it.id == id })
	if i < 0 {
		return
	}
	it := toasts[i]
	it.cancelTimer()
	it.toastVisible = false
	it.toastFocused = false
	s.toasts.Set(slices.Delete(slices.Clone(toasts), i, i+1))
	s.syncTimers()
}

func (s *notificationService) hideAllToasts() {
	if s == nil {
		return
	}
	toasts := s.toasts.Peek()
	if len(toasts) == 0 {
		return
	}
	for _, it := range toasts {
		it.cancelTimer()
		it.toastVisible = false
		it.toastFocused = false
	}
	s.toasts.Set(nil)
}

// dismiss permanently removes a notification by ID from both toasts and the
// Notification Center. An empty ID dismisses all notifications.
func (s *notificationService) dismiss(id string) {
	if s == nil {
		return
	}
	if id == "" {
		s.clearAll()
		return
	}
	items := s.items.Peek()
	i := slices.IndexFunc(items, func(it *notificationItem) bool { return it.id == id })
	if i < 0 {
		return
	}
	it := items[i]
	it.cancelTimer()
	it.toastVisible = false
	it.toastFocused = false

	nextItems := slices.Delete(slices.Clone(items), i, i+1)
	s.items.Set(nextItems)

	if toasts := s.toasts.Peek(); len(toasts) > 0 {
		if ti := slices.IndexFunc(toasts, func(o *notificationItem) bool { return o.id == id }); ti >= 0 {
			s.toasts.Set(slices.Delete(slices.Clone(toasts), ti, ti+1))
		}
	}
	s.recomputeUnread(nextItems)
	if s.selectedID.Peek() == id {
		if len(nextItems) == 0 {
			s.selectedID.Set("")
		} else {
			idx := min(i, len(nextItems)-1)
			s.selectedID.Set(nextItems[idx].id)
		}
	}
	s.syncTimers()
	if it.onClose != nil {
		it.onClose()
	}
}

func (s *notificationService) clearAll() {
	if s == nil {
		return
	}
	items := s.items.Peek()
	if len(items) == 0 {
		s.hideAllToasts()
		s.unreadCount.Set(0)
		s.selectedID.Set("")
		return
	}
	var closers []func()
	for _, it := range items {
		it.cancelTimer()
		it.toastVisible = false
		it.toastFocused = false
		if it.onClose != nil {
			closers = append(closers, it.onClose)
		}
	}
	s.items.Set(nil)
	s.toasts.Set(nil)
	s.unreadCount.Set(0)
	s.selectedID.Set("")
	for _, fn := range closers {
		fn()
	}
}

func (s *notificationService) openCenter(host *auxWindow) {
	if s == nil {
		return
	}
	s.hideAllToasts()
	items := s.items.Peek()
	for _, it := range items {
		it.unread = false
	}
	s.unreadCount.Set(0)
	s.selectedID.Set("")
	s.centerHost.Set(host)
	s.centerOpen.Set(true)
}

func (s *notificationService) closeCenter() {
	if s == nil {
		return
	}
	if !s.centerOpen.Peek() {
		return
	}
	s.centerOpen.Set(false)
	s.centerHost.Set(nil)
}

func (s *notificationService) toggleCenter(host *auxWindow) {
	if s == nil {
		return
	}
	if s.centerOpen.Peek() && s.centerHost.Peek() == host {
		s.closeCenter()
		return
	}
	s.openCenter(host)
}

func (s *notificationService) toggleDoNotDisturb() {
	if s == nil {
		return
	}
	s.doNotDisturb.Set(!s.doNotDisturb.Peek())
	s.persistState()
}

func (s *notificationService) toggleSourceSilenced(source string) {
	if s == nil || source == "" {
		return
	}
	next := maps.Clone(s.silencedSources.Peek())
	if next == nil {
		next = make(map[string]bool)
	}
	silencing := !next[source]
	if silencing {
		next[source] = true
	} else {
		delete(next, source)
	}
	s.silencedSources.Set(next)
	if silencing {
		s.hideToastsBySource(source)
	}
	s.persistState()
}

func (s *notificationService) hideToastsBySource(source string) {
	if s == nil || source == "" {
		return
	}
	toasts := s.toasts.Peek()
	if len(toasts) == 0 {
		return
	}
	kept := make([]*notificationItem, 0, len(toasts))
	changed := false
	for _, it := range toasts {
		if it.source == source {
			it.cancelTimer()
			it.toastVisible = false
			it.toastFocused = false
			changed = true
			continue
		}
		kept = append(kept, it)
	}
	if changed {
		s.toasts.Set(kept)
		s.syncTimers()
	}
}

func (s *notificationService) runAction(it *notificationItem, act notificationAction) {
	if it == nil {
		return
	}
	if !act.KeepOpen {
		s.dismiss(it.id)
	}
	if act.Run != nil {
		act.Run()
	}
}

func (s *notificationService) selectRelative(delta int) {
	if s == nil {
		return
	}
	items := s.items.Peek()
	if len(items) == 0 {
		return
	}
	cur := s.selectedID.Peek()
	idx := slices.IndexFunc(items, func(it *notificationItem) bool { return it.id == cur })
	if idx < 0 {
		if delta >= 0 {
			s.selectedID.Set(items[0].id)
		} else {
			s.selectedID.Set(items[len(items)-1].id)
		}
		return
	}
	next := (idx + delta + len(items)) % len(items)
	s.selectedID.Set(items[next].id)
}

func (s *notificationService) toggleSelectedExpanded() {
	if s == nil {
		return
	}
	cur := s.selectedID.Peek()
	if cur == "" {
		return
	}
	for _, it := range s.items.Peek() {
		if it.id == cur && it.canToggleExpand() {
			it.expanded.Set(!it.expanded.Peek())
			return
		}
	}
}

func (s *notificationService) dismissSelected() {
	if s == nil {
		return
	}
	if cur := s.selectedID.Peek(); cur != "" {
		s.dismiss(cur)
	}
}

func (s *notificationService) setToastHover(in bool) {
	if s == nil || s.hoveringToasts == in {
		return
	}
	s.hoveringToasts = in
	s.syncTimers()
}

func (s *notificationService) setToastFocus(it *notificationItem, in bool) {
	if s == nil || it == nil || it.toastFocused == in {
		return
	}
	it.toastFocused = in
	s.syncTimers()
}

func (s *notificationService) recomputeUnread(items []*notificationItem) {
	n := 0
	for _, it := range items {
		if it.unread {
			n++
		}
	}
	s.unreadCount.Set(n)
}

func (s *notificationService) cancelAllTimers() {
	for _, it := range s.items.Peek() {
		it.cancelTimer()
	}
}

func (s *notificationService) syncTimers() {
	if s == nil || s.ctx == nil {
		return
	}
	toasts := s.toasts.Peek()
	now := s.ctx.Now()
	paused := s.hoveringToasts || slices.ContainsFunc(toasts, func(it *notificationItem) bool { return it.toastFocused })
	for _, it := range toasts {
		if it.toastLeft < 0 {
			continue
		}
		switch {
		case paused && it.toastCancel != nil:
			it.cancelTimer()
			it.toastLeft = max(it.toastLeft-now.Sub(it.toastSince), 0)
		case !paused && it.toastCancel == nil:
			it.toastSince = now
			entry := it
			entry.toastCancel = s.ctx.After(entry.toastLeft, func() {
				entry.toastCancel = nil
				s.hideToast(entry.id)
			})
		}
	}
}

// --- App-level convenience API ---

func (a *app) ensureNotifications() *notificationService {
	if a.notifications == nil {
		a.notifications = newNotificationService()
	}
	return a.notifications
}

func (a *app) notify(req notificationRequest) string {
	if a == nil {
		return ""
	}
	return a.ensureNotifications().notify(req)
}

func (a *app) notifyInfo(source, message string) string {
	return a.notify(notificationRequest{
		Severity: notificationInfo,
		Title:    message,
		Source:   source,
	})
}

func (a *app) notifySuccess(source, message string) string {
	return a.notify(notificationRequest{
		Severity: notificationSuccess,
		Title:    message,
		Source:   source,
	})
}

func (a *app) notifyWarn(source, message string) string {
	return a.notify(notificationRequest{
		Severity: notificationWarning,
		Title:    message,
		Source:   source,
	})
}

func (a *app) notifyError(source, title, detail string) string {
	return a.notify(notificationRequest{
		Severity:    notificationError,
		Title:       title,
		Description: detail,
		Source:      source,
	})
}

func (a *app) dismissNotification(id string) {
	if a == nil || a.notifications == nil {
		return
	}
	a.notifications.dismiss(id)
}
