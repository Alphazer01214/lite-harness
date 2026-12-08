#include <ApplicationServices/ApplicationServices.h>
#include <CoreGraphics/CoreGraphics.h>
#include <CoreFoundation/CoreFoundation.h>
#include <math.h>
#include <stdlib.h>
#include <string.h>

typedef struct {
	int32_t x;
	int32_t y;
	int32_t width;
	int32_t height;
} lite_rect_t;

typedef struct {
	int32_t screen_width;
	int32_t screen_height;
	int32_t virtual_x;
	int32_t virtual_y;
	int32_t virtual_width;
	int32_t virtual_height;
	int32_t cursor_x;
	int32_t cursor_y;
	int32_t monitors;
	int32_t dpi;
} lite_screen_info_t;

typedef struct {
	uint64_t id;
	char title[512];
	char class_name[256];
	lite_rect_t rect;
	int32_t visible;
	int32_t minimized;
	int32_t foreground;
} lite_window_t;

static int lite_cf_number(CFDictionaryRef dictionary, CFStringRef key, double *value) {
	CFNumberRef number = CFDictionaryGetValue(dictionary, key);
	return number && CFNumberGetValue(number, kCFNumberDoubleType, value);
}

static void lite_cf_string(CFStringRef value, char *out, size_t capacity) {
	if (!value || !out || capacity == 0) {
		return;
	}
	if (!CFStringGetCString(value, out, capacity, kCFStringEncodingUTF8)) {
		out[0] = '\0';
	}
}

static int lite_dict_rect(CFDictionaryRef dictionary, lite_rect_t *out) {
	CFDictionaryRef bounds = CFDictionaryGetValue(dictionary, kCGWindowBounds);
	if (!bounds) {
		return 0;
	}
	CGRect rect;
	if (!CGRectMakeWithDictionaryRepresentation(bounds, &rect)) {
		return 0;
	}
	out->x = (int32_t)floor(CGRectGetMinX(rect));
	out->y = (int32_t)floor(CGRectGetMinY(rect));
	out->width = (int32_t)floor(CGRectGetWidth(rect));
	out->height = (int32_t)floor(CGRectGetHeight(rect));
	return out->width > 0 && out->height > 0;
}

static int lite_window_equal(AXUIElementRef window, const char *title, lite_rect_t rect) {
	CFStringRef ax_title = NULL;
	CGPoint position = {0};
	CGSize size = {0};
	AXValueRef position_value = NULL;
	AXValueRef size_value = NULL;
	int matches = 0;

	AXUIElementCopyAttributeValue(window, kAXTitleAttribute, (CFTypeRef *)&ax_title);
	AXUIElementCopyAttributeValue(window, kAXPositionAttribute, (CFTypeRef *)&position_value);
	AXUIElementCopyAttributeValue(window, kAXSizeAttribute, (CFTypeRef *)&size_value);
	if (position_value) {
		AXValueGetValue(position_value, kAXValueTypeCGPoint, &position);
	}
	if (size_value) {
		AXValueGetValue(size_value, kAXValueTypeCGSize, &size);
	}

	char ax_title_text[512] = {0};
	lite_cf_string(ax_title, ax_title_text, sizeof(ax_title_text));
	if (title && title[0] && strcmp(title, ax_title_text) != 0) {
		goto cleanup;
	}
	if (fabs(position.x - rect.x) > 3 || fabs(position.y - rect.y) > 3 ||
		fabs(size.width - rect.width) > 3 || fabs(size.height - rect.height) > 3) {
		goto cleanup;
	}
	matches = 1;

cleanup:
	if (ax_title) CFRelease(ax_title);
	if (position_value) CFRelease(position_value);
	if (size_value) CFRelease(size_value);
	return matches;
}

static int lite_ax_window_state(pid_t pid, const char *title, lite_rect_t rect, int *minimized, int *foreground) {
	if (!AXIsProcessTrusted()) {
		return -2;
	}
	AXUIElementRef app = AXUIElementCreateApplication(pid);
	if (!app) {
		return -1;
	}
	CFTypeRef focused_value = NULL;
	AXUIElementCopyAttributeValue(app, kAXFocusedWindowAttribute, &focused_value);
	AXUIElementRef focused = focused_value ? (AXUIElementRef)focused_value : NULL;

	CFArrayRef windows = NULL;
	AXUIElementCopyAttributeValue(app, kAXWindowsAttribute, (CFTypeRef *)&windows);
	if (!windows) {
		if (focused_value) CFRelease(focused_value);
		CFRelease(app);
		return -1;
	}

	int result = -3;
	for (CFIndex index = 0; index < CFArrayGetCount(windows); index++) {
		AXUIElementRef window = (AXUIElementRef)CFArrayGetValueAtIndex(windows, index);
		if (!lite_window_equal(window, title, rect)) {
			continue;
		}
		CFBooleanRef minimized_value = NULL;
		AXUIElementCopyAttributeValue(window, kAXMinimizedAttribute, (CFTypeRef *)&minimized_value);
		if (minimized_value) {
			*minimized = CFBooleanGetValue(minimized_value) ? 1 : 0;
			CFRelease(minimized_value);
		}
		if (focused) {
			*foreground = CFEqual(window, focused) ? 1 : 0;
		}
		result = 0;
		break;
	}

	CFRelease(windows);
	if (focused_value) CFRelease(focused_value);
	CFRelease(app);
	return result;
}

int lite_get_screen_info(lite_screen_info_t *out) {
	if (!out) {
		return -1;
	}
	uint32_t count = 0;
	if (CGGetActiveDisplayList(0, NULL, &count) != kCGErrorSuccess || count == 0) {
		return -1;
	}
	CGDirectDisplayID *displays = calloc(count, sizeof(*displays));
	if (!displays) {
		return -1;
	}
	if (CGGetActiveDisplayList(count, displays, &count) != kCGErrorSuccess) {
		free(displays);
		return -1;
	}

	CGRect virtual = CGDisplayBounds(displays[0]);
	for (uint32_t index = 1; index < count; index++) {
		virtual = CGRectUnion(virtual, CGDisplayBounds(displays[index]));
	}
	CGDirectDisplayID main_display = CGMainDisplayID();
	CGRect main_bounds = CGDisplayBounds(main_display);

	CGEventRef event = CGEventCreate(NULL);
	CGPoint cursor = event ? CGEventGetLocation(event) : CGPointZero;
	if (event) {
		CFRelease(event);
	}

	CGSize physical = CGDisplayScreenSize(main_display);
	double dpi = 72.0;
	if (physical.width > 0) {
		dpi = floor((CGDisplayPixelsWide(main_display) / physical.width) * 25.4 + 0.5);
	}
	if (dpi < 72) {
		dpi = 72;
	}

	out->screen_width = (int32_t)floor(CGRectGetWidth(main_bounds));
	out->screen_height = (int32_t)floor(CGRectGetHeight(main_bounds));
	out->virtual_x = (int32_t)floor(CGRectGetMinX(virtual));
	out->virtual_y = (int32_t)floor(CGRectGetMinY(virtual));
	out->virtual_width = (int32_t)floor(CGRectGetWidth(virtual));
	out->virtual_height = (int32_t)floor(CGRectGetHeight(virtual));
	out->cursor_x = (int32_t)floor(cursor.x);
	out->cursor_y = (int32_t)floor(cursor.y);
	out->monitors = (int32_t)count;
	out->dpi = (int32_t)dpi;
	free(displays);
	return 0;
}

int lite_check_screen_recording(void);


int lite_mouse_move(double x, double y) {
	CGEventRef event = CGEventCreateMouseEvent(NULL, kCGEventMouseMoved, CGPointMake(x, y), kCGMouseButtonLeft);
	if (!event) {
		return -1;
	}
	CGEventPost(kCGHIDEventTap, event);
	CFRelease(event);
	return 0;
}

int lite_mouse_button(int32_t button, int32_t down, double x, double y, int32_t has_position) {
	CGEventType type = kCGEventLeftMouseDown;
	CGMouseButton mouse_button = kCGMouseButtonLeft;
	if (button == 1) {
		type = down ? kCGEventRightMouseDown : kCGEventRightMouseUp;
		mouse_button = kCGMouseButtonRight;
	} else if (button == 2) {
		type = down ? kCGEventOtherMouseDown : kCGEventOtherMouseUp;
		mouse_button = kCGMouseButtonCenter;
	} else {
		type = down ? kCGEventLeftMouseDown : kCGEventLeftMouseUp;
	}
	CGPoint point = CGPointMake(x, y);
	if (!has_position) {
		CGEventRef current = CGEventCreate(NULL);
		if (current) {
			point = CGEventGetLocation(current);
			CFRelease(current);
		}
	}
	CGEventRef event = CGEventCreateMouseEvent(NULL, type, point, mouse_button);
	if (!event) {
		return -1;
	}
	CGEventPost(kCGHIDEventTap, event);
	CFRelease(event);
	return 0;
}

int lite_mouse_scroll(int32_t amount, int32_t horizontal) {
	int32_t y = horizontal ? 0 : amount;
	int32_t x = horizontal ? amount : 0;
	CGEventRef event = CGEventCreateScrollWheelEvent(NULL, kCGScrollEventUnitLine, horizontal ? 2 : 1, x, y);
	if (!event) {
		return -1;
	}
	CGEventPost(kCGHIDEventTap, event);
	CFRelease(event);
	return 0;
}

int lite_type_unicode(const uint16_t *units, int32_t count) {
	if (!units || count <= 0) {
		return -1;
	}
	CGEventRef down = CGEventCreateKeyboardEvent(NULL, 0, true);
	CGEventRef up = CGEventCreateKeyboardEvent(NULL, 0, false);
	if (!down || !up) {
		if (down) CFRelease(down);
		if (up) CFRelease(up);
		return -1;
	}
	CGEventKeyboardSetUnicodeString(down, (UniCharCount)count, (const UniChar *)units);
	CGEventKeyboardSetUnicodeString(up, (UniCharCount)count, (const UniChar *)units);
	CGEventPost(kCGHIDEventTap, down);
	CGEventPost(kCGHIDEventTap, up);
	CFRelease(down);
	CFRelease(up);
	return 0;
}

int lite_key_event(uint16_t key, int32_t down, uint64_t flags) {
	CGEventRef event = CGEventCreateKeyboardEvent(NULL, (CGKeyCode)key, down != 0);
	if (!event) {
		return -1;
	}
	CGEventSetFlags(event, (CGEventFlags)flags);
	CGEventPost(kCGHIDEventTap, event);
	CFRelease(event);
	return 0;
}

static int lite_window_from_dictionary(CFDictionaryRef dictionary, lite_window_t *out) {
	double id_value = 0;
	double layer = 0;
	if (!lite_cf_number(dictionary, kCGWindowNumber, &id_value)) {
		return 0;
	}
	if (lite_cf_number(dictionary, kCGWindowLayer, &layer) && layer != 0) {
		return 0;
	}
	if (!lite_dict_rect(dictionary, &out->rect)) {
		return 0;
	}
	out->id = (uint64_t)id_value;
	lite_cf_string(CFDictionaryGetValue(dictionary, kCGWindowName), out->title, sizeof(out->title));
	lite_cf_string(CFDictionaryGetValue(dictionary, kCGWindowOwnerName), out->class_name, sizeof(out->class_name));
	double onscreen = 0;
	out->visible = lite_cf_number(dictionary, kCGWindowIsOnscreen, &onscreen) && onscreen != 0;
	out->minimized = !out->visible;
	out->foreground = 0;
	double pid_value = 0;
	if (lite_cf_number(dictionary, kCGWindowOwnerPID, &pid_value)) {
		int minimized = 0;
		int foreground = 0;
		if (lite_ax_window_state((pid_t)pid_value, out->title, out->rect, &minimized, &foreground) == 0) {
			out->minimized = minimized;
			out->foreground = foreground;
		}
	}
	return 1;
}

int lite_list_windows(int32_t include_hidden, lite_window_t *out, int32_t capacity) {
	if (!out || capacity <= 0) {
		return -1;
	}
	CFArrayRef windows = CGWindowListCopyWindowInfo(kCGWindowListOptionAll, kCGNullWindowID);
	if (!windows) {
		return -1;
	}
	int count = 0;
	int marked_foreground = 0;
	for (CFIndex index = 0; index < CFArrayGetCount(windows) && count < capacity; index++) {
		CFDictionaryRef dictionary = CFArrayGetValueAtIndex(windows, index);
		lite_window_t item;
		if (!lite_window_from_dictionary(dictionary, &item)) {
			continue;
		}
		if (!include_hidden && !item.visible) {
			continue;
		}
		marked_foreground |= item.foreground;
		out[count++] = item;
	}
	if (!marked_foreground) {
		for (int index = 0; index < count; index++) {
			if (out[index].visible) {
				out[index].foreground = 1;
				break;
			}
		}
	}
	CFRelease(windows);
	return count;
}

int lite_get_window(uint64_t id, lite_window_t *out) {
	if (!out) {
		return -1;
	}
	lite_window_t windows[200];
	int count = lite_list_windows(1, windows, 200);
	if (count < 0) {
		return -1;
	}
	for (int index = 0; index < count; index++) {
		if (windows[index].id == id) {
			*out = windows[index];
			return 0;
		}
	}
	return -3;
}

int lite_focus_window(uint64_t id) {
	lite_window_t target;
	int result = lite_get_window(id, &target);
	if (result != 0) {
		return result;
	}
	if (!AXIsProcessTrusted()) {
		return -2;
	}

	pid_t pid = 0;
	CFArrayRef windows = CGWindowListCopyWindowInfo(kCGWindowListOptionAll, kCGNullWindowID);
	if (!windows) {
		return -1;
	}
	for (CFIndex index = 0; index < CFArrayGetCount(windows); index++) {
		CFDictionaryRef dictionary = CFArrayGetValueAtIndex(windows, index);
		double id_value = 0;
		double pid_value = 0;
		if (lite_cf_number(dictionary, kCGWindowNumber, &id_value) && (uint64_t)id_value == id) {
			lite_cf_number(dictionary, kCGWindowOwnerPID, &pid_value);
			pid = (pid_t)pid_value;
			break;
		}
	}
	CFRelease(windows);
	if (!pid) {
		return -3;
	}

	AXUIElementRef app = AXUIElementCreateApplication(pid);
	if (!app) {
		return -1;
	}
	AXUIElementSetAttributeValue(app, kAXFrontmostAttribute, kCFBooleanTrue);

	CFArrayRef ax_windows = NULL;
	AXUIElementCopyAttributeValue(app, kAXWindowsAttribute, (CFTypeRef *)&ax_windows);
	int raised = 0;
	if (ax_windows) {
		for (CFIndex index = 0; index < CFArrayGetCount(ax_windows); index++) {
			AXUIElementRef window = (AXUIElementRef)CFArrayGetValueAtIndex(ax_windows, index);
			if (!lite_window_equal(window, target.title, target.rect)) {
				continue;
			}
			AXUIElementSetAttributeValue(window, kAXMinimizedAttribute, kCFBooleanFalse);
			AXUIElementPerformAction(window, kAXRaiseAction);
			raised = 1;
			break;
		}
		CFRelease(ax_windows);
	}
	CFRelease(app);
	return raised ? 0 : -1;
}

int lite_check_accessibility(void) {
	return AXIsProcessTrusted() ? 0 : -2;
}

int lite_check_screen_recording(void) {
	if (CGPreflightScreenCaptureAccess()) {
		return 0;
	}
	CGRequestScreenCaptureAccess();
	return -2;
}

void lite_free(void *ptr) {
	free(ptr);
}
