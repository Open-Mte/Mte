package app

import (
	"runtime"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

var (
	popupMenuShadow     = s.BoxShadow{Y: 6, Blur: 26, Color: s.RGBA(0, 0, 0, 0.24)}
	popupMenuPanelStyle = s.Of(s.MinWidth(200), s.Padding(4), s.Radius(6), s.Shadow(popupMenuShadow))
	popupMenuItemStyle  = s.Of(s.Height(26), s.Padding(0, 10), s.Gap(16), s.Radius(4), s.FontSize(13))
	popupMenuSepStyle   = s.Of(s.Margin(4, 0))
)

func manageMenuShadow(platform string) s.BoxShadow {
	if platform == "windows" || platform == "darwin" {
		return s.BoxShadow{Y: 6, Blur: 26, Color: s.RGBA(0, 0, 0, 0.24)}
	}
	return s.BoxShadow{Y: 0, Blur: 8, Color: s.RGBA(0, 0, 0, 0.24)}
}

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
