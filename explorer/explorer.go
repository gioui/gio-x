// SPDX-License-Identifier: Unlicense OR MIT

package explorer

import (
	"errors"
	"io"
	"runtime"
	"sync"
	"sync/atomic"

	"gioui.org/app"
	"gioui.org/io/event"
)

var (
	// ErrUserDecline is returned when the user cancels a file or folder selector.
	ErrUserDecline = errors.New("user exited the file selector without selecting a file")

	// ErrNotAvailable is return when the current OS isn't supported.
	ErrNotAvailable = errors.New("current OS not supported")
)

type result struct {
	file  interface{}
	error error
}

// Explorer facilitates opening OS-native dialogs to choose files and create files.
type Explorer struct {
	id    int32
	mutex sync.Mutex

	// explorer holds OS-Specific content, it varies for each OS.
	*explorer
}

// active holds all explorer currently active, that may necessary for callback functions.
//
// Some OSes (Android, iOS, macOS) may call Golang exported functions as callback, but we need
// someway to link that callback with the respective explorer, in order to give them a response.
//
// In that case, a construction like `callback(..., id int32)` is used. Then, it's possible to get the explorer
// by lookup the active using the callback id.
//
// To avoid hold dead/unnecessary explorer, the active will be removed using `runtime.SetFinalizer` on the related
// Explorer.
var (
	active  = sync.Map{} // map[int32]*explorer
	counter = new(int32)
)

// NewExplorer creates a new Explorer for the given *app.Window.
// The given app.Window must be unique and you should call NewExplorer
// once per new app.Window.
//
// It's mandatory to use Explorer.ListenEvents on the same *app.Window.
func NewExplorer(w *app.Window) (e *Explorer) {
	e = &Explorer{
		explorer: newExplorer(w),
		id:       atomic.AddInt32(counter, 1),
	}

	active.Store(e.id, e.explorer)
	runtime.SetFinalizer(e, func(e *Explorer) { active.Delete(e.id) })

	return e
}

// ListenEvents must get all the events from Gio, in order to get the GioView. You must
// include that function where you listen for Gio events.
//
// Similar as:
//
//	select {
//	case e := <-window.Events():
//
//		explorer.ListenEvents(e)
//		switch e := e.(type) {
//			(( ... your code ...  ))
//		}
//	}
func (e *Explorer) ListenEvents(evt event.Event) {
	if e == nil {
		return
	}
	e.listenEvents(evt)
}

// ChooseFile shows the file selector, allowing the user to select a single file.
// Optionally, it's possible to define which file extensions is supported to
// be selected (such as `.jpg`, `.png`).
//
// Example: ChooseFile(".jpg", ".png") will only accept the selection of files with
// .jpg or .png extensions.
//
// In some platforms the resulting `io.ReadCloser` is a `os.File`, but it's not
// a guarantee.
//
// In most known browsers, when user clicks cancel then this function never returns.
//
// It's a blocking call, you should call it on a separated goroutine. For most OSes, only one
// ChooseFile or CreateFile, can happen at the same time, for each app.Window/Explorer.
func (e *Explorer) ChooseFile(extensions ...string) (io.ReadCloser, error) {
	if e == nil {
		return nil, ErrNotAvailable
	}

	if runtime.GOOS != "js" {
		e.mutex.Lock()
		defer e.mutex.Unlock()
	}

	return e.importFile(extensions...)
}

// ReadFile opens and returns a reader for the file at the given URI.
//
// The URI should be obtained from Explorer.ChooseFile().
// This method properly handles Android's Storage Access Framework (SAF) URIs,
// iOS document picker URIs, and standard file paths on desktop platforms.
//
// Example usage:
//
//	// Let user choose a file.
//	file, err := explorer.ChooseFile(".txt", ".pdf")
//	if err != nil {
//	    return err
//	}
//	defer file.Close()
//
//	// Read the file content
//	content, err := io.ReadAll(file)
//
// To persist and reuse the URI across app restarts:
//
//	// After choosing a file, get its URI
//	if f, ok := file.(*explorer.File); ok {
//	    uri := f.URI() // Save this URI for later use.
//
//	    // Later, read the same file using the saved URI.
//	    reader, err := explorer.ReadFile(uri)
//	    if err != nil {
//	        return err
//	    }
//	    defer reader.Close()
//	}
func (e *Explorer) ReadFile(uri string) (r io.ReadCloser, err error) {
	if e == nil {
		return nil, ErrNotAvailable
	}

	if runtime.GOOS != "js" {
		e.mutex.Lock()
		defer e.mutex.Unlock()
	}

	return e.readFile(uri)
}

// ChooseFiles shows the files selector, allowing the user to select multiple files.
// Optionally, it's possible to define which file extensions is supported to
// be selected (such as `.jpg`, `.png`).
//
// Example: ChooseFiles(".jpg", ".png") will only accept the selection of files with
// .jpg or .png extensions.
//
// In some platforms the resulting `io.ReadCloser` is a `os.File`, but it's not
// a guarantee.
//
// In most known browsers, when user clicks cancel then this function never returns.
//
// It's a blocking call, you should call it on a separated goroutine. For most OSes, only one
// ChooseFile{,s} or CreateFile, can happen at the same time, for each app.Window/Explorer.
func (e *Explorer) ChooseFiles(extensions ...string) ([]io.ReadCloser, error) {
	if e == nil {
		return nil, ErrNotAvailable
	}

	if runtime.GOOS != "js" {
		e.mutex.Lock()
		defer e.mutex.Unlock()
	}

	return e.importFiles(extensions...)
}

// ChooseFolder opens a native folder picker and returns the selected path.
//
// It is available on Linux, macOS, and Windows. On other platforms it returns ErrNotAvailable.
// ChooseFolder blocks until the dialog closes.
func (e *Explorer) ChooseFolder() (string, error) {
	if e == nil {
		return "", ErrNotAvailable
	}

	if runtime.GOOS != "js" {
		e.mutex.Lock()
		defer e.mutex.Unlock()
	}

	return e.chooseFolder()
}

// CreateFile opens the file selector, and writes the given content into
// some file, which the use can choose the location.
//
// It's important to close the `io.WriteCloser`. In some platforms the
// file will be saved only when the writer is closer.
//
// In some platforms the resulting `io.WriteCloser` is a `os.File`, but it's not
// a guarantee.
//
// It's a blocking call, you should call it on a separated goroutine. For most OSes, only one
// ChooseFile or CreateFile, can happen at the same time, for each app.Window/Explorer.
func (e *Explorer) CreateFile(name string) (io.WriteCloser, error) {
	if e == nil {
		return nil, ErrNotAvailable
	}

	if runtime.GOOS != "js" {
		e.mutex.Lock()
		defer e.mutex.Unlock()
	}

	return e.exportFile(name)
}

// SaveFilePath opens the file selector like CreateFile, but returns the
// chosen path instead of a writer. It neither creates nor truncates the
// file, so the caller decides when and how to write it, for example to a
// temporary file that it renames over the path once the content is
// complete. An existing file then stays intact until that point, and a
// crash leaves no empty file behind.
//
// In a sandbox the selector may grant access to the chosen file only: in
// the macOS App Sandbox creating another file next to it fails, and the
// path does not stay usable in a later launch.
//
// It is available where the selector returns a path in the file system
// (macOS, Linux, Windows); elsewhere it returns ErrNotAvailable, use
// CreateFile there.
//
// It's a blocking call, you should call it on a separated goroutine. Like
// ChooseFile and CreateFile, only one can happen at the same time, for each
// app.Window/Explorer.
func (e *Explorer) SaveFilePath(name string) (string, error) {
	if e == nil {
		return "", ErrNotAvailable
	}

	if runtime.GOOS != "js" {
		e.mutex.Lock()
		defer e.mutex.Unlock()
	}

	return e.exportPath(name)
}

var (
	DefaultExplorer *Explorer
)

// ListenEventsWindow calls Explorer.ListenEvents on DefaultExplorer,
// and creates a new Explorer, if needed.
//
// Deprecated: Use NewExplorer instead.
func ListenEventsWindow(win *app.Window, event event.Event) {
	if DefaultExplorer == nil {
		DefaultExplorer = NewExplorer(win)
	}
	DefaultExplorer.ListenEvents(event)
}

// ReadFile calls Explorer.ChooseFile on DefaultExplorer.
//
// Deprecated: Use NewExplorer and Explorer.ChooseFile instead.
func ReadFile(extensions ...string) (io.ReadCloser, error) {
	return DefaultExplorer.ChooseFile(extensions...)
}

// WriteFile calls Explorer.CreateFile on DefaultExplorer.
//
// Deprecated: Use NewExplorer and Explorer.CreateFile instead.
func WriteFile(name string) (io.WriteCloser, error) {
	return DefaultExplorer.CreateFile(name)
}
