//go:build linux && cgo

// Linux/X11 抓屏实现（cgo + libX11，运行时 dlopen libXfixes）。
// 文件内包含 import "C"，因此只能在启用 cgo 的 Linux 构建中编译；
// 未启用 cgo 的 Linux 构建使用 capture_linux.go（//go:build linux && !cgo）中的降级实现。
// Cursor 结构体定义在无构建标签的 cursor.go 中，所有平台与构建组合都能找到。

package capture

/*
#cgo LDFLAGS: -lX11 -ldl
#include <stdlib.h>
#include <string.h>
#include <dlfcn.h>
#include <X11/Xlib.h>
#include <X11/Xutil.h>
#include <X11/Xatom.h>

// 本机只装了运行库 libXfixes.so.3（没有 -dev 头文件），
// 所以这里手动声明用到的类型和函数，并在运行时用 dlopen 加载。
typedef struct {
	short x, y;
	unsigned short width, height;
	unsigned short xhot, yhot;
	unsigned long cursor_serial;
	unsigned long *pixels;
	unsigned int atom;
	char *name;
} XFixesCursorImageL;

typedef XFixesCursorImageL *(*xfixes_get_cursor_fn)(Display *);
typedef int (*xfixes_query_fn)(Display *, int *, int *);

static xfixes_get_cursor_fn p_xfixes_get_cursor = NULL;
static xfixes_query_fn p_xfixes_query = NULL;

static int xfixes_load(void) {
	if (p_xfixes_get_cursor && p_xfixes_query) return 1;
	void *h = dlopen("libXfixes.so.3", RTLD_LAZY);
	if (!h) h = dlopen("libXfixes.so", RTLD_LAZY);
	if (!h) return 0;
	p_xfixes_get_cursor = (xfixes_get_cursor_fn)dlsym(h, "XFixesGetCursorImage");
	p_xfixes_query = (xfixes_query_fn)dlsym(h, "XFixesQueryExtension");
	return p_xfixes_get_cursor && p_xfixes_query;
}

// X 出错时默认会直接结束进程；这里改成直接忽略，让 XGetImage 返回 NULL 由 Go 侧重试
static int ignore_x_error(Display *d, XErrorEvent *e) { (void)d; (void)e; return 0; }

static void x_install_error_handler(void) { XSetErrorHandler(ignore_x_error); }

static int x_screen_size(Display *dpy, int *w, int *h) {
	int s = DefaultScreen(dpy);
	*w = DisplayWidth(dpy, s);
	*h = DisplayHeight(dpy, s);
	return s;
}

static Window x_root(Display *dpy) { return DefaultRootWindow(dpy); }

// 抓取根窗口一帧，直接拷贝到调用方提供的缓冲（避免每帧 malloc/free 并由 Go 再次拷贝）。
// dst_cap 为缓冲容量：成功返回 1；抓取失败返回 0；缓冲不足时把所需字节数写入 *out_len 并返回 -1。
static int x_grab_into(Display *dpy, Window root, int w, int h,
                       unsigned char *dst, int dst_cap, int *out_len, int *out_bpl) {
	XImage *img = XGetImage(dpy, root, 0, 0, (unsigned)w, (unsigned)h, AllPlanes, ZPixmap);
	if (!img) return 0;
	int bpl = img->bytes_per_line;
	int len = bpl * img->height;
	*out_len = len;
	*out_bpl = bpl;
	if (!dst || dst_cap < len) {
		XDestroyImage(img);
		return -1;
	}
	memcpy(dst, img->data, (size_t)len);
	XDestroyImage(img);
	return 1;
}

// 抓取指定窗口一帧（窗口内容本身，不要求窗口在最前面），直接拷贝到调用方提供的缓冲。
// 通过 x,y 返回窗口左上角的屏幕坐标，w/h 返回窗口当前尺寸；返回值含义同 x_grab_into。
static int x_grab_win_into(Display *dpy, Window win, int *x, int *y, int *w, int *h,
                           unsigned char *dst, int dst_cap, int *out_len, int *out_bpl) {
	XWindowAttributes attr;
	if (!XGetWindowAttributes(dpy, win, &attr)) return 0;
	if (attr.map_state != IsViewable || attr.width <= 0 || attr.height <= 0) return 0;
	int rx = attr.x, ry = attr.y;
	Window child;
	XTranslateCoordinates(dpy, win, DefaultRootWindow(dpy), 0, 0, &rx, &ry, &child);
	XImage *img = XGetImage(dpy, win, 0, 0, (unsigned)attr.width, (unsigned)attr.height, AllPlanes, ZPixmap);
	if (!img) return 0;
	int bpl = img->bytes_per_line;
	int len = bpl * img->height;
	*x = rx;
	*y = ry;
	*w = img->width;
	*h = img->height;
	*out_len = len;
	*out_bpl = bpl;
	if (!dst || dst_cap < len) {
		XDestroyImage(img);
		return -1;
	}
	memcpy(dst, img->data, (size_t)len);
	XDestroyImage(img);
	return 1;
}

// ---------------------------- 可投屏窗口枚举 ----------------------------

typedef struct {
	unsigned long id;
	int x, y, w, h;
	char *title;
	char *cls;
	unsigned long pid;
} x_win_info;

static char *x_strdup(const char *s) {
	if (!s) return NULL;
	size_t n = strlen(s) + 1;
	char *p = (char *)malloc(n);
	if (p) memcpy(p, s, n);
	return p;
}

static char *x_get_text_prop(Display *dpy, Window w, Atom prop, Atom req_type) {
	Atom actual_type; int actual_format; unsigned long nitems, bytes_after;
	unsigned char *data = NULL;
	char *res = NULL;
	if (XGetWindowProperty(dpy, w, prop, 0, 1024, False, req_type,
			&actual_type, &actual_format, &nitems, &bytes_after, &data) == Success && data) {
		if (actual_format == 8 && nitems > 0) {
			while (nitems > 0 && data[nitems - 1] == 0) nitems--;
			if (nitems > 0) {
				res = (char *)malloc((size_t)nitems + 1);
				if (res) {
					memcpy(res, data, (size_t)nitems);
					res[nitems] = 0;
				}
			}
		}
		XFree(data);
	}
	return res;
}

static int x_prop_has_atom(Display *dpy, Window w, Atom prop, Atom want) {
	if (!prop || !want) return 0;
	Atom actual_type; int actual_format; unsigned long nitems, bytes_after;
	unsigned char *data = NULL;
	int found = 0;
	if (XGetWindowProperty(dpy, w, prop, 0, 64, False, XA_ATOM,
			&actual_type, &actual_format, &nitems, &bytes_after, &data) == Success && data) {
		if (actual_format == 32) {
			Atom *atoms = (Atom *)data;
			for (unsigned long i = 0; i < nitems; i++) {
				if (atoms[i] == want) { found = 1; break; }
			}
		}
		XFree(data);
	}
	return found;
}

// 枚举可投屏窗口：优先用 EWMH 的 _NET_CLIENT_LIST（真实应用窗口，WM 可能把它们嵌在 frame 窗口里）；
// 没有该属性时退回递归扫描根窗口树。跳过桌面/任务栏/菜单等辅助窗口。
typedef struct {
	Display *dpy;
	Window root;
	Atom a_net_name, a_utf8, a_type, a_pid, a_state, a_hidden;
	Atom skip[8];
} x_enum_ctx;

static int x_try_window(x_enum_ctx *ctx, Window w, x_win_info *xi) {
	Display *dpy = ctx->dpy;
	XWindowAttributes attr;
	if (!XGetWindowAttributes(dpy, w, &attr)) return 0;
	if (attr.map_state != IsViewable || attr.override_redirect) return 0;
	if (attr.width < 160 || attr.height < 100) return 0;
	if (ctx->a_state && x_prop_has_atom(dpy, w, ctx->a_state, ctx->a_hidden)) return 0;
	for (int i = 0; i < 8; i++) {
		if (x_prop_has_atom(dpy, w, ctx->a_type, ctx->skip[i])) return 0;
	}
	char *title = NULL;
	if (ctx->a_net_name && ctx->a_utf8) title = x_get_text_prop(dpy, w, ctx->a_net_name, ctx->a_utf8);
	if (!title || !title[0]) {
		char *name = NULL;
		if (XFetchName(dpy, w, &name) && name) {
			if (title) free(title);
			title = x_strdup(name);
			XFree(name);
		}
	}
	char *cls = NULL;
	XClassHint ch;
	if (XGetClassHint(dpy, w, &ch)) {
		const char *c = ch.res_name ? ch.res_name : ch.res_class;
		if (c) cls = x_strdup(c);
		if (ch.res_name) XFree(ch.res_name);
		if (ch.res_class) XFree(ch.res_class);
	}
	if ((!title || !title[0]) && (!cls || !cls[0])) {
		if (title) free(title);
		if (cls) free(cls);
		return 0;
	}
	if (!title || !title[0]) {
		if (title) free(title);
		title = x_strdup(cls ? cls : "未命名窗口");
	}
	unsigned long pid = 0;
	if (ctx->a_pid) {
		Atom at; int af; unsigned long ni, ba; unsigned char *d = NULL;
		if (XGetWindowProperty(dpy, w, ctx->a_pid, 0, 1, False, XA_CARDINAL, &at, &af, &ni, &ba, &d) == Success && d) {
			if (af == 32 && ni >= 1) pid = (unsigned long)(*(long *)d);
			XFree(d);
		}
	}
	int rx = attr.x, ry = attr.y;
	Window cr;
	XTranslateCoordinates(dpy, w, ctx->root, 0, 0, &rx, &ry, &cr);
	xi->id = w; xi->x = rx; xi->y = ry; xi->w = attr.width; xi->h = attr.height;
	xi->title = title; xi->cls = cls; xi->pid = pid;
	return 1;
}

static void x_scan_tree(x_enum_ctx *ctx, Window w, int depth, x_win_info *arr, int *n, int maxn) {
	if (*n >= maxn || depth > 2) return;
	if (x_try_window(ctx, w, &arr[*n])) { (*n)++; return; }
	XWindowAttributes a;
	if (!XGetWindowAttributes(ctx->dpy, w, &a)) return;
	if (a.map_state != IsViewable) return;
	Window rr, pr, *ch = NULL; unsigned int nc = 0;
	if (!XQueryTree(ctx->dpy, w, &rr, &pr, &ch, &nc)) return;
	for (int i = (int)nc - 1; i >= 0 && *n < maxn; i--) {
		x_scan_tree(ctx, ch[i], depth + 1, arr, n, maxn);
	}
	if (ch) XFree(ch);
}

static int x_list_windows(Display *dpy, Window root, x_win_info **out, int *count) {
	*out = NULL; *count = 0;
	x_enum_ctx ctx;
	memset(&ctx, 0, sizeof(ctx));
	ctx.dpy = dpy; ctx.root = root;
	ctx.a_net_name = XInternAtom(dpy, "_NET_WM_NAME", True);
	ctx.a_utf8 = XInternAtom(dpy, "UTF8_STRING", True);
	ctx.a_type = XInternAtom(dpy, "_NET_WM_WINDOW_TYPE", True);
	ctx.a_pid = XInternAtom(dpy, "_NET_WM_PID", True);
	ctx.a_state = XInternAtom(dpy, "_NET_WM_STATE", True);
	ctx.a_hidden = XInternAtom(dpy, "_NET_WM_STATE_HIDDEN", True);
	const char *skip_names[] = {
		"_NET_WM_WINDOW_TYPE_DESKTOP", "_NET_WM_WINDOW_TYPE_DOCK",
		"_NET_WM_WINDOW_TYPE_TOOLTIP", "_NET_WM_WINDOW_TYPE_MENU",
		"_NET_WM_WINDOW_TYPE_DROPDOWN_MENU", "_NET_WM_WINDOW_TYPE_POPUP_MENU",
		"_NET_WM_WINDOW_TYPE_NOTIFICATION", "_NET_WM_WINDOW_TYPE_DND"
	};
	for (int i = 0; i < 8; i++) ctx.skip[i] = XInternAtom(dpy, skip_names[i], True);

	const int maxn = 256;
	x_win_info *arr = (x_win_info *)calloc((size_t)maxn, sizeof(x_win_info));
	if (!arr) return 0;
	int n = 0;

	// 1) EWMH 客户端列表（真实应用窗口）
	Atom a_clients = XInternAtom(dpy, "_NET_CLIENT_LIST", True);
	int got = 0;
	if (a_clients) {
		Atom at; int af; unsigned long ni = 0, ba = 0;
		unsigned char *data = NULL;
		if (XGetWindowProperty(dpy, root, a_clients, 0, 4096, False, XA_WINDOW,
				&at, &af, &ni, &ba, &data) == Success && data) {
			if (af == 32 && ni > 0) {
				Window *list = (Window *)data;
				for (unsigned long i = ni; i > 0 && n < maxn; i--) {
					if (x_try_window(&ctx, list[i - 1], &arr[n])) n++;
				}
				got = 1;
			}
			XFree(data);
		}
	}
	// 2) 没有 EWMH 列表时，递归扫描根窗口树（跳过 frame 包装层，找到真正的应用窗口）
	if (!got || n == 0) {
		Window rr, pr, *children = NULL; unsigned int nc = 0;
		if (XQueryTree(dpy, root, &rr, &pr, &children, &nc)) {
			for (int i = (int)nc - 1; i >= 0 && n < maxn; i--) {
				x_scan_tree(&ctx, children[i], 0, arr, &n, maxn);
			}
			if (children) XFree(children);
		}
	}
	*out = arr; *count = n;
	return 1;
}

static void x_free_windows(x_win_info *arr, int n) {
	if (!arr) return;
	for (int i = 0; i < n; i++) {
		if (arr[i].title) free(arr[i].title);
		if (arr[i].cls) free(arr[i].cls);
	}
	free(arr);
}

// 取鼠标指针：位置 + 形状（RGBA）。返回 1 成功，0 无，-1 不支持
static int x_cursor(Display *dpy, int *x, int *y, int *w, int *h, int *xhot, int *yhot,
                    unsigned long *serial, unsigned char **out, int *count) {
	if (!xfixes_load()) return -1;
	int ev = 0, er = 0;
	if (!p_xfixes_query(dpy, &ev, &er)) return -1;
	XFixesCursorImageL *c = p_xfixes_get_cursor(dpy);
	if (!c) return 0;
	unsigned char *buf = NULL;
	int n = (int)c->width * (int)c->height;
	if (n > 0 && c->width <= 512 && c->height <= 512) {
		buf = (unsigned char *)malloc((size_t)n * 4);
		if (buf) {
			for (int i = 0; i < n; i++) {
				unsigned long p = c->pixels[i];
				buf[i*4+0] = (unsigned char)((p >> 16) & 0xFF); // R
				buf[i*4+1] = (unsigned char)((p >> 8) & 0xFF);  // G
				buf[i*4+2] = (unsigned char)(p & 0xFF);         // B
				buf[i*4+3] = (unsigned char)((p >> 24) & 0xFF); // A
			}
		}
	}
	*x = c->x; *y = c->y; *w = c->width; *h = c->height;
	*xhot = c->xhot; *yhot = c->yhot; *serial = c->cursor_serial;
	*out = buf; *count = n;
	XFree(c);
	return buf ? 1 : 0;
}
*/
import "C"

import (
	"errors"
	"fmt"
	"log"
	"unsafe"
)

// Capture 封装一个 X11 显示连接，非线程安全，只在抓屏协程里使用。
type Capture struct {
	dpy      *C.Display
	root     C.Window
	W, H     int
	buf      []byte
	cursorOK bool
}

// OpenCapture 连接 X 显示并查询屏幕尺寸。
func OpenCapture(display string) (*Capture, error) {
	C.x_install_error_handler()
	cs := C.CString(display)
	defer C.free(unsafe.Pointer(cs))
	dpy := C.XOpenDisplay(cs)
	if dpy == nil {
		return nil, fmt.Errorf("无法连接 X 显示 %q，请确认已登录图形桌面，或用 --display 指定", display)
	}
	c := &Capture{dpy: dpy, root: C.x_root(dpy), cursorOK: true}
	var w, h C.int
	C.x_screen_size(dpy, &w, &h)
	c.W, c.H = int(w), int(h)
	if c.W <= 0 || c.H <= 0 {
		C.XCloseDisplay(dpy)
		return nil, errors.New("读取屏幕尺寸失败")
	}
	return c, nil
}

// Grab 抓取一帧全屏画面。返回的切片在下次 Grab 前有效（内部复用缓冲区）。
// 像素布局为 BGRX（每像素 4 字节），bpl 为每行字节数。
func (c *Capture) Grab() (data []byte, bpl int, ok bool) {
	if cap(c.buf) < c.W*c.H*4 {
		c.buf = make([]byte, c.W*c.H*4)
	}
	for attempt := 0; attempt < 3; attempt++ {
		var n, b C.int
		r := C.x_grab_into(c.dpy, c.root, C.int(c.W), C.int(c.H),
			(*C.uchar)(unsafe.Pointer(&c.buf[0])), C.int(cap(c.buf)), &n, &b)
		switch {
		case r == 0:
			return nil, 0, false
		case r > 0:
			c.buf = c.buf[:int(n)]
			return c.buf, int(b), true
		default: // r < 0：缓冲不足（每行可能有对齐填充），按实际所需长度扩容后重试
			if int(n) <= cap(c.buf) {
				return nil, 0, false
			}
			c.buf = make([]byte, int(n))
		}
	}
	return nil, 0, false
}

// GrabWindow 抓取指定窗口的一帧（直接取窗口内容，不要求窗口在最前面、不被遮挡）。
// 返回的切片在下次 Grab/GrabWindow 前有效；同时返回窗口左上角的屏幕坐标 wx, wy 与当前宽高 w, h。
func (c *Capture) GrabWindow(id uint64) (data []byte, bpl, w, h, wx, wy int, ok bool) {
	if id == 0 {
		return nil, 0, 0, 0, 0, 0, false
	}
	// 先按屏幕大小预留缓冲；窗口更大时 C 侧返回 -1 并给出所需长度，再扩容重试
	if cap(c.buf) < c.W*c.H*4 {
		c.buf = make([]byte, c.W*c.H*4)
	}
	for attempt := 0; attempt < 3; attempt++ {
		var x, y, sw, sh, n, b C.int
		r := C.x_grab_win_into(c.dpy, C.Window(id), &x, &y, &sw, &sh,
			(*C.uchar)(unsafe.Pointer(&c.buf[0])), C.int(cap(c.buf)), &n, &b)
		switch {
		case r == 0:
			return nil, 0, 0, 0, 0, 0, false
		case r > 0:
			c.buf = c.buf[:int(n)]
			return c.buf, int(b), int(sw), int(sh), int(x), int(y), true
		default: // r < 0：缓冲不足，按实际所需长度扩容后重试
			if int(n) <= cap(c.buf) {
				return nil, 0, 0, 0, 0, 0, false
			}
			c.buf = make([]byte, int(n))
		}
	}
	return nil, 0, 0, 0, 0, 0, false
}

// ListWindows 枚举当前可投屏的顶层窗口。
// 单独打开一个 X 连接，避免和抓屏协程共用 Display（Xlib 连接非线程安全）。
func ListWindows(display string) ([]WindowInfo, error) {
	C.x_install_error_handler()
	cs := C.CString(display)
	defer C.free(unsafe.Pointer(cs))
	dpy := C.XOpenDisplay(cs)
	if dpy == nil {
		return nil, fmt.Errorf("无法连接 X 显示 %q", display)
	}
	defer C.XCloseDisplay(dpy)

	var arr *C.x_win_info
	var n C.int
	if C.x_list_windows(dpy, C.x_root(dpy), &arr, &n) == 0 {
		return nil, errors.New("枚举窗口失败")
	}
	defer C.x_free_windows(arr, n)

	out := make([]WindowInfo, 0, int(n))
	if n > 0 {
		items := unsafe.Slice(arr, int(n))
		for _, w := range items {
			wi := WindowInfo{
				ID:     fmt.Sprintf("0x%x", uint64(w.id)),
				X:      int(w.x),
				Y:      int(w.y),
				Width:  int(w.w),
				Height: int(w.h),
				PID:    uint64(w.pid),
			}
			if w.title != nil {
				wi.Title = C.GoString(w.title)
			}
			if w.cls != nil {
				wi.Class = C.GoString(w.cls)
			}
			out = append(out, wi)
		}
	}
	return out, nil
}

// Cursor 获取当前鼠标指针；不支持或失败时返回 nil（并自动停用）。
func (c *Capture) Cursor() *Cursor {
	if !c.cursorOK {
		return nil
	}
	var x, y, w, h, xh, yh C.int
	var serial C.ulong
	var out *C.uchar
	var count C.int
	r := C.x_cursor(c.dpy, &x, &y, &w, &h, &xh, &yh, &serial, &out, &count)
	if r < 0 {
		c.cursorOK = false
		log.Printf("提示: 无法启用鼠标指针叠加（XFixes 不可用），只共享画面")
		return nil
	}
	if r == 0 || out == nil {
		return nil
	}
	rgba := C.GoBytes(unsafe.Pointer(out), count*4)
	C.free(unsafe.Pointer(out))
	return &Cursor{
		X: int(x), Y: int(y), W: int(w), H: int(h),
		HotX: int(xh), HotY: int(yh), Serial: uint64(serial), RGBA: rgba,
	}
}
