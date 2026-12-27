package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unsafe"

	"github.com/wailsapp/wails/v2/pkg/options"
	wailswin "github.com/wailsapp/wails/v2/pkg/options/windows"
	"golang.org/x/sys/windows"
)

// Wails and its dialogs are not available until the profile is open.
func showDatabaseError(path string, cause error) {
	lang, _, _ := windows.NewLazySystemDLL("kernel32.dll").NewProc("GetUserDefaultUILanguage").Call()
	text := "TunePort could not open the local database.\n\n%s\n%s\n\nDo not delete this file: it also stores matching decisions. Close TunePort and back up the entire folder first:\n%s\n\nCheck permissions and free space. If the database is damaged, restore it from a working backup."
	if lang&0x3ff == 0x19 {
		text = "TunePort не удалось открыть локальную базу данных.\n\n%s\n%s\n\nНе удаляйте файл: в нём также хранятся решения по сопоставлению треков. Закройте TunePort и сначала сделайте резервную копию всей папки:\n%s\n\nПроверьте права доступа и свободное место. Если база повреждена, восстановите её из исправной копии."
	}
	body, _ := windows.UTF16PtrFromString(fmt.Sprintf(text, path, cause, filepath.Dir(path)))
	title, _ := windows.UTF16PtrFromString("TunePort")
	_, _ = windows.MessageBox(0, body, title, windows.MB_OK|windows.MB_ICONERROR|windows.MB_SETFOREGROUND)
}

// WINDOWPLACEMENT uses workspace coordinates and preserves the normal
// rectangle while maximised. Windows adjusts it if a monitor was removed.
type placement struct {
	Length, Flags, Show    uint32
	MinX, MinY, MaxX, MaxY int32
	Normal                 windows.Rect
}

type windowState struct {
	Bounds    windows.Rect
	Maximised bool
}

func configureWindows(opts *options.App, path string) {
	// WebView2 is checked before the frontend can read its language preference.
	langs, _ := windows.GetUserPreferredUILanguages(windows.MUI_LANGUAGE_NAME)
	if len(langs) > 0 && strings.EqualFold(strings.SplitN(langs[0], "-", 2)[0], "ru") {
		m := wailswin.DefaultMessages()
		m.MissingRequirements = "TunePort · Microsoft Edge WebView2"
		m.InstallationRequired = "Для запуска TunePort нужен Microsoft Edge WebView2 Runtime. Нажмите ОК, чтобы скачать и установить его с сайта Microsoft. Дождитесь окончания загрузки."
		m.UpdateRequired = "Обновите Microsoft Edge WebView2 Runtime для запуска TunePort. Нажмите ОК для загрузки и установки обновления с сайта Microsoft."
		m.Webview2NotInstalled = "Не установлен WebView2 Runtime"
		m.Error = "Ошибка TunePort"
		m.FailedToInstall = "Не удалось установить WebView2 Runtime. Проверьте подключение или установите компонент с сайта Microsoft вручную."
		m.WebView2ProcessCrash = "Работа WebView2 прервана. Перезапустите TunePort."
		opts.Windows.Messages = m
	}
	user32 := windows.NewLazySystemDLL("user32.dll")
	find := user32.NewProc("FindWindowW")
	get := user32.NewProc("GetWindowPlacement")
	set := user32.NewProc("SetWindowPlacement")
	class, _ := windows.UTF16PtrFromString(opts.Windows.WindowClassName)
	current := func() (uintptr, placement) {
		h, _, _ := find.Call(uintptr(unsafe.Pointer(class)), 0)
		var pid uint32
		if _, err := windows.GetWindowThreadProcessId(windows.HWND(h), &pid); err != nil || pid != uint32(os.Getpid()) {
			return 0, placement{}
		}
		var p placement
		p.Length = uint32(unsafe.Sizeof(p))
		if ok, _, _ := get.Call(h, uintptr(unsafe.Pointer(&p))); ok == 0 {
			return 0, placement{}
		}
		return h, p
	}
	const normal, minimised, maximised, restoreMax = 1, 2, 3, 2
	opts.OnDomReady = func(context.Context) {
		b, err := os.ReadFile(path)
		var saved windowState
		if err != nil || json.Unmarshal(b, &saved) != nil {
			return
		}
		r := saved.Bounds
		w, h := int64(r.Right)-int64(r.Left), int64(r.Bottom)-int64(r.Top)
		if w < int64(opts.MinWidth) || h < int64(opts.MinHeight) || w > 32768 || h > 32768 {
			return
		}
		handle, p := current()
		if handle == 0 {
			return
		}
		p.Normal, p.Show, p.Flags = r, normal, 0
		if saved.Maximised {
			p.Show = maximised
		}
		set.Call(handle, uintptr(unsafe.Pointer(&p)))
	}
	opts.OnBeforeClose = func(context.Context) bool {
		if handle, p := current(); handle != 0 {
			maxed := p.Show == maximised || p.Show == minimised && p.Flags&restoreMax != 0
			_ = writeFile(path, windowState{p.Normal, maxed})
		}
		return false
	}
}
