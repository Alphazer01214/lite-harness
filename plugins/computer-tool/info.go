package main

import "encoding/json"

var (
	screenshotParameters = json.RawMessage(`{
  "type": "object",
  "properties": {
    "window_id": {
      "type": "integer",
      "minimum": 1,
      "description": "Optional window handle from computer_window_list. Captures the window's current screen area."
    },
    "region": {
      "type": "object",
      "properties": {
        "x": {"type": "integer"},
        "y": {"type": "integer"},
        "width": {"type": "integer", "minimum": 1},
        "height": {"type": "integer", "minimum": 1}
      },
      "required": ["x", "y", "width", "height"],
      "additionalProperties": false
    },
    "max_width": {
      "type": "integer",
      "minimum": 64,
      "maximum": 4096,
      "description": "Downscale so the image width does not exceed this value. Omit to use the plugin config."
    },
    "inline": {
      "type": "boolean",
      "description": "Attach the PNG to the tool result for vision models. Omit to use the plugin config."
    }
  },
  "additionalProperties": false
}`)

	screenInfoParameters = json.RawMessage(`{
  "type": "object",
  "properties": {},
  "additionalProperties": false
}`)

	mouseParameters = json.RawMessage(`{
  "type": "object",
  "properties": {
    "action": {
      "type": "string",
      "enum": ["move", "click", "double_click", "right_click", "middle_click", "drag", "scroll", "down", "up"]
    },
    "x": {"type": "integer", "description": "Virtual-screen pixel X coordinate."},
    "y": {"type": "integer", "description": "Virtual-screen pixel Y coordinate."},
    "to_x": {"type": "integer", "description": "Drag end X coordinate."},
    "to_y": {"type": "integer", "description": "Drag end Y coordinate."},
    "amount": {
      "type": "integer",
      "description": "Scroll notches. Positive scrolls up or left; negative scrolls down or right."
    },
    "horizontal": {
      "type": "boolean",
      "description": "Scroll sideways instead of vertically."
    },
    "from_screenshot": {
      "type": "boolean",
      "description": "Interpret x, y, to_x and to_y as pixel coordinates in the last computer_screenshot image. The plugin maps them back to virtual-screen pixels."
    }
  },
  "required": ["action"],
  "additionalProperties": false
}`)

	keyboardParameters = json.RawMessage(`{
  "type": "object",
  "properties": {
    "action": {"type": "string", "enum": ["type", "press"]},
    "text": {"type": "string", "description": "Text for action=type. Newlines and tabs are supported."},
    "keys": {
      "type": "string",
      "description": "Key or chord for action=press, for example enter, tab, ctrl+c, alt+tab, ctrl+shift+s."
    }
  },
  "required": ["action"],
  "additionalProperties": false
}`)

	windowListParameters = json.RawMessage(`{
  "type": "object",
  "properties": {
    "include_hidden": {"type": "boolean", "description": "Include hidden top-level windows."}
  },
  "additionalProperties": false
}`)

	windowFocusParameters = json.RawMessage(`{
  "type": "object",
  "properties": {
    "window_id": {"type": "integer", "minimum": 1, "description": "Window handle from computer_window_list."}
  },
  "required": ["window_id"],
  "additionalProperties": false
}`)

	browserLaunchParameters = json.RawMessage(`{
  "type": "object",
  "properties": {
    "url": {"type": "string", "description": "Optional first page to open."},
    "headless": {"type": "boolean", "description": "Run without a visible window. Omit to use the plugin config."}
  },
  "additionalProperties": false
}`)

	browserConnectParameters = json.RawMessage(`{
  "type": "object",
  "properties": {
    "endpoint": {
      "type": "string",
      "description": "HTTP DevTools endpoint of a running Chrome or Edge, defaults to http://127.0.0.1:9222."
    },
    "ws_url": {
      "type": "string",
      "description": "Direct browser WebSocket URL. Overrides endpoint discovery when present."
    },
    "target_id": {
      "type": "string",
      "description": "Existing page target id to attach to instead of creating a new tab."
    },
    "new_tab": {
      "type": "boolean",
      "description": "Open a new tab instead of reusing an existing page. Defaults to true."
    }
  },
  "additionalProperties": false
}`)

	browserNavigateParameters = json.RawMessage(`{
  "type": "object",
  "properties": {
    "url": {"type": "string", "minLength": 1, "description": "http, https, file, about or data URL."},
    "timeout_ms": {"type": "integer", "minimum": 1, "maximum": 120000}
  },
  "required": ["url"],
  "additionalProperties": false
}`)

	browserSnapshotParameters = json.RawMessage(`{
  "type": "object",
  "properties": {
    "max_elements": {"type": "integer", "minimum": 1, "maximum": 300}
  },
  "additionalProperties": false
}`)

	browserClickParameters = json.RawMessage(`{
  "type": "object",
  "properties": {
    "ref": {"type": "string", "description": "Element ref from browser_snapshot, for example e12."},
    "selector": {"type": "string", "description": "CSS selector used when ref is absent."},
    "x": {"type": "integer", "description": "Viewport X coordinate used when ref and selector are absent."},
    "y": {"type": "integer", "description": "Viewport Y coordinate used when ref and selector are absent."},
    "button": {"type": "string", "enum": ["left", "right", "middle"]},
    "click_count": {"type": "integer", "minimum": 1, "maximum": 3}
  },
  "additionalProperties": false
}`)

	browserTypeParameters = json.RawMessage(`{
  "type": "object",
  "properties": {
    "ref": {"type": "string", "description": "Element ref from browser_snapshot."},
    "selector": {"type": "string", "description": "CSS selector used when ref is absent."},
    "text": {"type": "string"},
    "clear": {"type": "boolean", "description": "Select existing content first so the text replaces it."},
    "submit": {"type": "boolean", "description": "Press Enter after typing."}
  },
  "required": ["text"],
  "additionalProperties": false
}`)

	browserPressParameters = json.RawMessage(`{
  "type": "object",
  "properties": {
    "keys": {"type": "string", "minLength": 1, "description": "Key or chord, for example enter, tab, ctrl+l, alt+arrowleft."}
  },
  "required": ["keys"],
  "additionalProperties": false
}`)

	browserEvalParameters = json.RawMessage(`{
  "type": "object",
  "properties": {
    "expression": {"type": "string", "minLength": 1},
    "await_promise": {"type": "boolean", "description": "Wait for a returned Promise to settle. Defaults to true."}
  },
  "required": ["expression"],
  "additionalProperties": false
}`)

	browserScreenshotParameters = json.RawMessage(`{
  "type": "object",
  "properties": {
    "full_page": {"type": "boolean", "description": "Capture the whole scrollable page instead of the viewport."},
    "inline": {"type": "boolean", "description": "Attach the PNG to the tool result for vision models."}
  },
  "additionalProperties": false
}`)

	browserCloseParameters = json.RawMessage(`{
  "type": "object",
  "properties": {},
  "additionalProperties": false
}`)
)

func (p *plugin) toolInfo() infoResponse {
	return infoResponse{
		Capability: "computer",
		Tools: []toolInfo{
			{
				Name: "computer_screenshot",
				Description: "Capture the local screen, one visible window, or a screen region as PNG. " +
					"Coordinates are virtual-screen pixels. Take a screenshot before mouse actions to inspect the current state. " +
					"Use window_id from computer_window_list to capture a single window. " +
					"The PNG is attached to the tool result for vision models when inline is enabled. " +
					"Coordinates read from the image can be passed to computer_mouse with from_screenshot=true.",
				Parameters: screenshotParameters,
				Method:     "screenshot",
			},
			{
				Name:        "computer_screen_info",
				Description: "Return the screen size, virtual desktop bounds, cursor position, monitor count and DPI.",
				Parameters:  screenInfoParameters,
				Method:      "screen_info",
			},
			{
				Name: "computer_mouse",
				Description: "Move or click the mouse using virtual-screen pixel coordinates. " +
					"click, double_click, right_click and middle_click act at x,y. " +
					"drag uses x,y as the start point and to_x,to_y as the end point. " +
					"scroll uses amount in wheel notches at x,y; positive scrolls up, horizontal=true scrolls sideways. " +
					"down and up press or release the left button at the current or given position. " +
					"When coordinates come from a computer_screenshot image, set from_screenshot=true so scaling is handled.",
				Parameters: mouseParameters,
				Method:     "mouse",
			},
			{
				Name: "computer_keyboard",
				Description: "Type text or press a key or chord on the desktop. " +
					"action=type sends text as Unicode input. " +
					"action=press accepts single keys or chords such as enter, tab, ctrl+c, alt+tab and ctrl+shift+s.",
				Parameters: keyboardParameters,
				Method:     "keyboard",
			},
			{
				Name: "computer_window_list",
				Description: "List top-level windows with window_id, title, class, bounds, minimized and foreground flags. " +
					"Use the id with computer_window_focus or computer_screenshot.",
				Parameters: windowListParameters,
				Method:     "window_list",
			},
			{
				Name:        "computer_window_focus",
				Description: "Restore and bring a top-level window to the foreground.",
				Parameters:  windowFocusParameters,
				Method:      "window_focus",
			},
			{
				Name: "browser_launch",
				Description: "Launch a dedicated Chrome or Edge instance with a plugin-owned profile and connect over the DevTools Protocol. " +
					"Call this or browser_connect before any other browser tool. " +
					"browser_close or plugin shutdown closes the launched browser.",
				Parameters: browserLaunchParameters,
				Method:     "browser_launch",
			},
			{
				Name: "browser_connect",
				Description: "Connect to an existing Chrome or Edge DevTools endpoint, for example http://127.0.0.1:9222. " +
					"A new tab is opened by default so the user's current tab is untouched. " +
					"Call browser_navigate and browser_snapshot afterwards.",
				Parameters: browserConnectParameters,
				Method:     "browser_connect",
			},
			{
				Name:        "browser_navigate",
				Description: "Navigate the controlled tab to an http, https, file, about or data URL and wait until readyState is complete.",
				Parameters:  browserNavigateParameters,
				Method:      "browser_navigate",
			},
			{
				Name: "browser_snapshot",
				Description: "Return the page title, URL, visible text and a numbered list of interactive elements. " +
					"Each element gets a ref such as e12. Pass that ref to browser_click or browser_type. " +
					"Call this after every navigation or DOM change.",
				Parameters: browserSnapshotParameters,
				Method:     "browser_snapshot",
			},
			{
				Name: "browser_click",
				Description: "Click an element by ref from browser_snapshot, by CSS selector, or at viewport coordinates x,y. " +
					"The element is scrolled into view before the click.",
				Parameters: browserClickParameters,
				Method:     "browser_click",
			},
			{
				Name: "browser_type",
				Description: "Focus an element by ref or selector, optionally replace its content, insert text, and optionally press Enter. " +
					"Use browser_press for keyboard shortcuts.",
				Parameters: browserTypeParameters,
				Method:     "browser_type",
			},
			{
				Name:        "browser_press",
				Description: "Press a key or chord in the controlled tab, for example enter, tab, ctrl+l, ctrl+c or alt+arrowleft.",
				Parameters:  browserPressParameters,
				Method:      "browser_press",
			},
			{
				Name:        "browser_eval",
				Description: "Evaluate a JavaScript expression in the controlled tab and return its JSON-serializable value.",
				Parameters:  browserEvalParameters,
				Method:      "browser_eval",
			},
			{
				Name:        "browser_screenshot",
				Description: "Capture the controlled tab as PNG. full_page captures the whole scrollable page.",
				Parameters:  browserScreenshotParameters,
				Method:      "browser_screenshot",
			},
			{
				Name: "browser_close",
				Description: "Close the controlled tab and end the browser session. " +
					"If the plugin launched the browser, the browser process is closed too; " +
					"an externally connected browser is only detached.",
				Parameters: browserCloseParameters,
				Method:     "browser_close",
			},
		},
	}
}
