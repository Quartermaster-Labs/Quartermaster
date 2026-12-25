package main

import (
	"fmt"
	"runtime"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
)

// The C API, loaded at run time. Nothing links against GTK or WebKitGTK, so this
// cross-compiles from any host with CGO off, and a machine without WebKitGTK
// gets an error it can report instead of a program the loader refuses to start.
//
// webkit2gtk-4.1 (GTK 3) rather than webkitgtk-6.0 (GTK 4): 4.1 is packaged by
// every distribution the installer supports, back to Ubuntu 22.04 and Debian 12.
const (
	libGTK    = "libgtk-3.so.0"
	libWebKit = "libwebkit2gtk-4.1.so.0"
)

type ptr = uintptr

const userDirDownload = 2 // G_USER_DIRECTORY_DOWNLOAD

var (
	gSetPrgname       func(string)
	gIdleAdd          func(cb, data ptr) uint32
	gFree             func(ptr)
	gObjectNewWith    func(gtype ptr, n uint32, names, values unsafe.Pointer) ptr
	gSignalConnect    func(obj ptr, name string, cb, data, destroy ptr, flags int32) uint64
	gValueInit        func(v unsafe.Pointer, gtype ptr) ptr
	gValueSetString   func(v unsafe.Pointer, s string)
	gTypeIsA          func(obj, gtype ptr) bool
	gdkProgramClass   func(string)
	gdkDisplayDefault func() ptr
	gdkDefaultSeat    func(display ptr) ptr
	gdkSeatPointer    func(seat ptr) ptr
	gdkDevicePosition func(dev, screen ptr, x, y unsafe.Pointer)

	gtkInitCheck       func(argc, argv ptr) bool
	gtkMain            func()
	gtkMainQuit        func()
	gtkWindowNew       func(kind int32) ptr
	gtkWindowTitle     func(win ptr, title string)
	gtkWindowIcon      func(win ptr, name string)
	gtkWindowDefault   func(win ptr, w, h int32)
	gtkWindowTitlebar  func(win, widget ptr)
	gtkWindowPresent   func(win ptr)
	gtkWindowIconify   func(win ptr)
	gtkWindowMaximize  func(win ptr)
	gtkWindowRestore   func(win ptr)
	gtkWindowMaximized func(win ptr) bool
	gtkWindowSize      func(win ptr, w, h unsafe.Pointer)
	gtkWindowDrag      func(win ptr, button, x, y int32, time uint32)
	gtkWindowClose     func(win ptr)
	gtkBoxNew          func(orientation, spacing int32) ptr
	gtkNoShowAll       func(widget ptr, v bool)
	gtkShowAll         func(widget ptr)
	gtkHide            func(widget ptr)
	gtkIsVisible       func(widget ptr) bool
	gtkDestroy         func(widget ptr)
	gtkMinSize         func(widget ptr, w, h int32)
	gtkAdd             func(container, widget ptr)
	gtkShowURI         func(win ptr, uri string, time uint32, err ptr) bool

	gObjectUnref      func(obj ptr)
	gUserDir          func(kind int32) string
	gtkChooserNew     func(title string, parent ptr, action int32, accept, cancel string) ptr
	gtkChooserConfirm func(chooser ptr, on bool)
	gtkChooserFolder  func(chooser ptr, dir string) bool
	gtkChooserName    func(chooser ptr, name string)
	gtkChooserURI     func(chooser ptr) ptr
	gtkDialogRun      func(dialog ptr) int32

	gtkChooserFilename func(chooser ptr) ptr

	gtkWindowPosition  func(win ptr, position int32)
	gtkWindowResizable func(win ptr, on bool)
	gtkBorder          func(container ptr, width uint32)
	gtkPackEnd         func(box, child ptr, expand, fill bool, padding uint32)
	gtkMarginTop       func(widget ptr, margin int32)
	gtkVAlign          func(widget ptr, align int32)
	gtkVisible         func(widget ptr, on bool)
	gtkSensitive       func(widget ptr, on bool)
	gtkGrabFocus       func(widget ptr)
	gtkStyle           func(widget ptr) ptr
	gtkClassAdd        func(style ptr, class string)
	gtkClassRemove     func(style ptr, class string)
	gtkClassHas        func(style ptr, class string) bool
	gtkStyleNew        func() ptr
	gtkStylePath       func(style, path ptr)
	gtkStyleValue      func(style ptr, property string, state uint32, value unsafe.Pointer)
	gtkStyleSheet      func(screen, provider ptr, priority uint32)
	gtkCSSNew          func() ptr
	gtkCSSLoad         func(provider ptr, css string, length int, err ptr) bool
	gtkPathNew         func() ptr
	gtkPathAdd         func(path, gtype ptr) int32
	gtkPathName        func(path ptr, pos int32, name string)
	gtkPathClass       func(path ptr, pos int32, class string)
	gtkPathUnref       func(path ptr)
	gtkWindowType      func() ptr
	gtkGdkWindow       func(widget ptr) ptr
	gdkWindowState     func(gdkWindow ptr) uint32
	gdkScreenDefault   func() ptr
	gtkLabelNew        func(text string) ptr
	gtkLabelText       func(label ptr, text string)
	gtkLabelMarkup     func(label ptr, markup string)
	gtkLabelWrap       func(label ptr, on bool)
	gtkLabelMaxChars   func(label ptr, n int32)
	gtkLabelXAlign     func(label ptr, align float32)
	gtkButtonNew       func(text string) ptr
	gtkSpinnerNew      func() ptr
	gtkSpinnerStart    func(spinner ptr)

	wkDownloadTo        func(download ptr, uri string)
	wkDownloadOverwrite func(download ptr, on bool)
	wkDownloadCancel    func(download ptr)

	wkDataManagerType  func() ptr
	wkContextNew       func(dataManager ptr) ptr
	wkContextCookies   func(ctx ptr) ptr
	wkCookiesPersist   func(cookies ptr, file string, storage int32)
	wkAllowCert        func(ctx, cert ptr, host string)
	wkViewNew          func(ctx ptr) ptr
	wkViewLoad         func(view ptr, uri string)
	wkViewStop         func(view ptr)
	wkViewURI          func(view ptr) string
	wkViewRunScript    func(view ptr, script string, cancellable, cb, data ptr)
	wkViewBackground   func(view ptr, rgba unsafe.Pointer)
	wkViewSettings     func(view ptr) ptr
	wkViewContent      func(view ptr) ptr
	wkSetMediaStream   func(settings ptr, on bool)
	wkSetClipboard     func(settings ptr, on bool)
	wkSetDevExtras     func(settings ptr, on bool)
	wkSetConsoleStdout func(settings ptr, on bool)
	wkContentHandler   func(content ptr, name string) bool
	wkContentAddScript func(content, script ptr)
	wkScriptNew        func(src string, frames, when int32, allow, block ptr) ptr
	wkResultValue      func(result ptr) ptr
	jscToString        func(value ptr) ptr
	wkPolicyAction     func(decision ptr) ptr
	wkPolicyIgnore     func(decision ptr)
	wkActionRequest    func(action ptr) ptr
	wkRequestURI       func(request ptr) string
	wkPermissionAllow  func(request ptr)
	wkMediaRequestType func() ptr
	wkMediaIsVideo     func(request ptr) bool
)

// load opens a library and resolves functions from it. A library handle also
// finds the symbols of what it depends on, so the GLib, GObject and GDK functions
// resolve through GTK's.
func load(title, file string, functions map[string]any) (err error) {
	// RegisterLibFunc panics on a missing symbol, which here means a version too
	// old to have it. That is one more reason to use the browser, not a crash.
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("incompatible %s: %v", title, r)
		}
	}()
	lib, err := purego.Dlopen(file, purego.RTLD_NOW|purego.RTLD_GLOBAL)
	if err != nil {
		return fmt.Errorf("%s is not installed: %w", title, err)
	}
	for name, fn := range functions {
		purego.RegisterLibFunc(fn, lib, name)
	}
	return nil
}

func loadGTK() error {
	return load("GTK 3", libGTK, map[string]any{
		"g_set_prgname":                                  &gSetPrgname,
		"g_idle_add":                                     &gIdleAdd,
		"g_free":                                         &gFree,
		"g_object_new_with_properties":                   &gObjectNewWith,
		"g_signal_connect_data":                          &gSignalConnect,
		"g_value_init":                                   &gValueInit,
		"g_value_set_string":                             &gValueSetString,
		"g_type_check_instance_is_a":                     &gTypeIsA,
		"gdk_set_program_class":                          &gdkProgramClass,
		"gdk_display_get_default":                        &gdkDisplayDefault,
		"gdk_display_get_default_seat":                   &gdkDefaultSeat,
		"gdk_seat_get_pointer":                           &gdkSeatPointer,
		"gdk_device_get_position":                        &gdkDevicePosition,
		"gtk_init_check":                                 &gtkInitCheck,
		"gtk_main":                                       &gtkMain,
		"gtk_main_quit":                                  &gtkMainQuit,
		"gtk_window_new":                                 &gtkWindowNew,
		"gtk_window_set_title":                           &gtkWindowTitle,
		"gtk_window_set_icon_name":                       &gtkWindowIcon,
		"gtk_window_set_default_size":                    &gtkWindowDefault,
		"gtk_window_set_titlebar":                        &gtkWindowTitlebar,
		"gtk_window_present":                             &gtkWindowPresent,
		"gtk_window_iconify":                             &gtkWindowIconify,
		"gtk_window_maximize":                            &gtkWindowMaximize,
		"gtk_window_unmaximize":                          &gtkWindowRestore,
		"gtk_window_is_maximized":                        &gtkWindowMaximized,
		"gtk_window_get_size":                            &gtkWindowSize,
		"gtk_window_begin_move_drag":                     &gtkWindowDrag,
		"gtk_window_close":                               &gtkWindowClose,
		"gtk_box_new":                                    &gtkBoxNew,
		"gtk_widget_set_no_show_all":                     &gtkNoShowAll,
		"gtk_widget_show_all":                            &gtkShowAll,
		"gtk_widget_hide":                                &gtkHide,
		"gtk_widget_get_visible":                         &gtkIsVisible,
		"gtk_widget_destroy":                             &gtkDestroy,
		"gtk_widget_set_size_request":                    &gtkMinSize,
		"gtk_container_add":                              &gtkAdd,
		"gtk_show_uri_on_window":                         &gtkShowURI,
		"g_object_unref":                                 &gObjectUnref,
		"g_get_user_special_dir":                         &gUserDir,
		"gtk_file_chooser_native_new":                    &gtkChooserNew,
		"gtk_native_dialog_run":                          &gtkDialogRun,
		"gtk_file_chooser_get_uri":                       &gtkChooserURI,
		"gtk_file_chooser_set_current_name":              &gtkChooserName,
		"gtk_file_chooser_set_current_folder":            &gtkChooserFolder,
		"gtk_file_chooser_set_do_overwrite_confirmation": &gtkChooserConfirm,
		"gtk_file_chooser_get_filename":                  &gtkChooserFilename,
		"gtk_window_set_position":                        &gtkWindowPosition,
		"gtk_window_set_resizable":                       &gtkWindowResizable,
		"gtk_container_set_border_width":                 &gtkBorder,
		"gtk_box_pack_end":                               &gtkPackEnd,
		"gtk_widget_set_margin_top":                      &gtkMarginTop,
		"gtk_widget_set_valign":                          &gtkVAlign,
		"gtk_widget_set_visible":                         &gtkVisible,
		"gtk_widget_set_sensitive":                       &gtkSensitive,
		"gtk_widget_grab_focus":                          &gtkGrabFocus,
		"gtk_widget_get_style_context":                   &gtkStyle,
		"gtk_style_context_add_class":                    &gtkClassAdd,
		"gtk_style_context_remove_class":                 &gtkClassRemove,
		"gtk_style_context_has_class":                    &gtkClassHas,
		"gtk_style_context_new":                          &gtkStyleNew,
		"gtk_style_context_set_path":                     &gtkStylePath,
		"gtk_style_context_get_property":                 &gtkStyleValue,
		"gtk_style_context_add_provider_for_screen":      &gtkStyleSheet,
		"gtk_css_provider_new":                           &gtkCSSNew,
		"gtk_css_provider_load_from_data":                &gtkCSSLoad,
		"gtk_widget_path_new":                            &gtkPathNew,
		"gtk_widget_path_append_type":                    &gtkPathAdd,
		"gtk_widget_path_iter_set_object_name":           &gtkPathName,
		"gtk_widget_path_iter_add_class":                 &gtkPathClass,
		"gtk_widget_path_unref":                          &gtkPathUnref,
		"gtk_window_get_type":                            &gtkWindowType,
		"gtk_widget_get_window":                          &gtkGdkWindow,
		"gdk_window_get_state":                           &gdkWindowState,
		"gdk_screen_get_default":                         &gdkScreenDefault,
		"gtk_label_new":                                  &gtkLabelNew,
		"gtk_label_set_text":                             &gtkLabelText,
		"gtk_label_set_markup":                           &gtkLabelMarkup,
		"gtk_label_set_line_wrap":                        &gtkLabelWrap,
		"gtk_label_set_max_width_chars":                  &gtkLabelMaxChars,
		"gtk_label_set_xalign":                           &gtkLabelXAlign,
		"gtk_button_new_with_label":                      &gtkButtonNew,
		"gtk_spinner_new":                                &gtkSpinnerNew,
		"gtk_spinner_start":                              &gtkSpinnerStart,
	})
}

func loadWebKit() error {
	return load("WebKitGTK", libWebKit, map[string]any{
		"webkit_website_data_manager_get_type":                        &wkDataManagerType,
		"webkit_web_context_new_with_website_data_manager":            &wkContextNew,
		"webkit_web_context_get_cookie_manager":                       &wkContextCookies,
		"webkit_cookie_manager_set_persistent_storage":                &wkCookiesPersist,
		"webkit_web_context_allow_tls_certificate_for_host":           &wkAllowCert,
		"webkit_web_view_new_with_context":                            &wkViewNew,
		"webkit_web_view_load_uri":                                    &wkViewLoad,
		"webkit_web_view_stop_loading":                                &wkViewStop,
		"webkit_web_view_get_uri":                                     &wkViewURI,
		"webkit_web_view_set_background_color":                        &wkViewBackground,
		"webkit_web_view_get_settings":                                &wkViewSettings,
		"webkit_web_view_get_user_content_manager":                    &wkViewContent,
		"webkit_settings_set_enable_media_stream":                     &wkSetMediaStream,
		"webkit_settings_set_javascript_can_access_clipboard":         &wkSetClipboard,
		"webkit_settings_set_enable_developer_extras":                 &wkSetDevExtras,
		"webkit_settings_set_enable_write_console_messages_to_stdout": &wkSetConsoleStdout,
		"webkit_user_content_manager_register_script_message_handler": &wkContentHandler,
		"webkit_user_content_manager_add_script":                      &wkContentAddScript,
		"webkit_user_script_new":                                      &wkScriptNew,
		"webkit_javascript_result_get_js_value":                       &wkResultValue,
		"jsc_value_to_string":                                         &jscToString,
		"webkit_navigation_policy_decision_get_navigation_action":     &wkPolicyAction,
		"webkit_policy_decision_ignore":                               &wkPolicyIgnore,
		"webkit_navigation_action_get_request":                        &wkActionRequest,
		"webkit_uri_request_get_uri":                                  &wkRequestURI,
		"webkit_permission_request_allow":                             &wkPermissionAllow,
		"webkit_user_media_permission_request_get_type":               &wkMediaRequestType,
		"webkit_user_media_permission_is_for_video_device":            &wkMediaIsVideo,
		"webkit_download_set_destination":                             &wkDownloadTo,
		"webkit_download_set_allow_overwrite":                         &wkDownloadOverwrite,
		"webkit_download_cancel":                                      &wkDownloadCancel,
		"webkit_web_view_run_javascript":                              &wkViewRunScript,
	})
}

// newDataManager keeps the page's storage under dir instead of the default
// ~/.local/share/<program>, which is the packaged install's own directory.
//
// Built through g_object_new_with_properties because the obvious constructor,
// webkit_website_data_manager_new, is variadic and those cannot be called safely
// without a C compiler.
func newDataManager(dir string) ptr {
	const gTypeString = 16 << 2
	names := [2]*byte{cString("base-data-directory"), cString("base-cache-directory")}
	var values [2][3]uint64 // GValue is 24 bytes
	for i := range values {
		gValueInit(unsafe.Pointer(&values[i]), gTypeString)
		gValueSetString(unsafe.Pointer(&values[i]), dir)
	}
	return gObjectNewWith(wkDataManagerType(), 2, unsafe.Pointer(&names), unsafe.Pointer(&values))
}

// useActivationToken passes on the desktop's permission to come to the front. X11
// has no such thing, and neither has a GTK built without Wayland.
func useActivationToken(token string) {
	if token == "" {
		return
	}
	waylandType, err := purego.Dlsym(purego.RTLD_DEFAULT, "gdk_wayland_display_get_type")
	if err != nil {
		return
	}
	setID, err := purego.Dlsym(purego.RTLD_DEFAULT, "gdk_wayland_display_set_startup_notification_id")
	if err != nil {
		return
	}
	display := gdkDisplayDefault()
	gtype, _, _ := purego.SyscallN(waylandType)
	if gTypeIsA(display, gtype) {
		id := cString(token)
		purego.SyscallN(setID, display, uintptr(unsafe.Pointer(id)))
		runtime.KeepAlive(id)
	}
}

func cString(s string) *byte { return &append([]byte(s), 0)[0] }

// goString copies a C string, which stays owned by the caller.
func goString(p ptr) string {
	if p == 0 {
		return ""
	}
	// Through the address of p, so vet does not read this as Go pointer
	// arithmetic: the pointer comes from C.
	base := *(*unsafe.Pointer)(unsafe.Pointer(&p))
	n := 0
	for *(*byte)(unsafe.Add(base, n)) != 0 {
		n++
	}
	return string(unsafe.Slice((*byte)(base), n))
}

func connect(obj ptr, signal string, cb any) {
	gSignalConnect(obj, signal, purego.NewCallback(cb), 0, 0, 0)
}

// onMain runs fn on the GTK thread. Every GTK and WebKit call has to happen
// there; g_idle_add is the one function that may be called from anywhere.
func onMain(fn func()) {
	mainQueue.Lock()
	mainQueue.fns = append(mainQueue.fns, fn)
	mainQueue.Unlock()
	gIdleAdd(drainCallback(), 0)
}

var mainQueue struct {
	sync.Mutex
	fns []func()
}

// One callback for the life of the process: purego never frees them.
var drainCallback = sync.OnceValue(func() ptr {
	return purego.NewCallback(func(ptr) ptr {
		mainQueue.Lock()
		fns := mainQueue.fns
		mainQueue.fns = nil
		mainQueue.Unlock()
		for _, fn := range fns {
			fn()
		}
		return 0 // G_SOURCE_REMOVE
	})
})
