package app

import (
	"runtime"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

var (
	popupMenuPanelStyle = s.Of(s.MinWidth(200), s.Padding(4), s.Radius(6))
	popupMenuItemStyle  = s.Of(s.Height(26), s.Padding(0, 10), s.Gap(16), s.Radius(4), s.FontSize(13))
	popupMenuSepStyle   = s.Of(s.Margin(4, 0))
)

func (a *app) platform() string {
	if a != nil {
		if a.goos != "" {
			return a.goos
		}
		if a.manager != nil && a.manager.goos != "" {
			return a.manager.goos
		}
	}
	return runtime.GOOS
}

func (a *app) usesPopoverMenus() bool {
	goos := a.platform()
	return goos == "windows" || goos == "linux"
}

func (a *app) stylePopupMenu(m *ui.Menu) {
	if !a.usesPopoverMenus() {
		return
	}
	m.Style(popupMenuPanelStyle).ItemStyle(popupMenuItemStyle).SeparatorStyle(popupMenuSepStyle)
}
