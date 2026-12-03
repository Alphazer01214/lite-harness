package main

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"
)

var computerRefPattern = regexp.MustCompile(`^e[0-9]{1,4}$`)

type pageElement struct {
	Ref      string `json:"ref"`
	Tag      string `json:"tag"`
	Type     string `json:"type,omitempty"`
	Role     string `json:"role,omitempty"`
	Name     string `json:"name,omitempty"`
	Value    string `json:"value,omitempty"`
	Href     string `json:"href,omitempty"`
	Checked  *bool  `json:"checked,omitempty"`
	Disabled bool   `json:"disabled,omitempty"`
	Expanded string `json:"expanded,omitempty"`
	X        int    `json:"x"`
	Y        int    `json:"y"`
	Width    int    `json:"width"`
	Height   int    `json:"height"`
}

type pageSnapshot struct {
	URL       string        `json:"url"`
	Title     string        `json:"title"`
	Text      string        `json:"text"`
	Elements  []pageElement `json:"elements"`
	Total     int           `json:"total"`
	Truncated bool          `json:"truncated"`
}

const snapshotScript = `(() => {
  const maxElements = %d;
  document.querySelectorAll("[data-computer-ref]").forEach((el) => el.removeAttribute("data-computer-ref"));
  const candidates = Array.from(document.querySelectorAll(
    'a[href],button,input,textarea,select,summary,[role],[contenteditable="true"],[onclick],[tabindex]:not([tabindex="-1"])'
  ));
  const isVisible = (el) => {
    const rect = el.getBoundingClientRect();
    if (rect.width <= 1 || rect.height <= 1) return false;
    const style = window.getComputedStyle(el);
    return style.visibility !== "hidden" && style.display !== "none" && style.opacity !== "0";
  };
  const nameOf = (el) => {
    let labelText = "";
    if (el.labels && el.labels.length > 0) labelText = String(el.labels[0].innerText || "").trim();
    const name = el.getAttribute("aria-label") || labelText ||
      el.getAttribute("placeholder") || el.getAttribute("title") ||
      el.getAttribute("alt") || String(el.innerText || "").trim();
    return name.replace(/\s+/g, " ").slice(0, 100);
  };
  const elements = [];
  let total = 0;
  for (const el of candidates) {
    if (!isVisible(el)) continue;
    total += 1;
    if (elements.length >= maxElements) continue;
    const rect = el.getBoundingClientRect();
    const ref = "e" + (elements.length + 1);
    el.setAttribute("data-computer-ref", ref);
    const item = {
      ref: ref,
      tag: el.tagName.toLowerCase(),
      role: el.getAttribute("role") || "",
      name: nameOf(el),
      x: Math.round(rect.left + rect.width / 2),
      y: Math.round(rect.top + rect.height / 2),
      width: Math.round(rect.width),
      height: Math.round(rect.height),
      disabled: !!el.disabled
    };
    if (el.type) item.type = el.type;
    if (el.tagName === "A") item.href = String(el.getAttribute("href") || "").slice(0, 300);
    if (el.type === "password") item.value = "***";
    else if ("value" in el) item.value = String(el.value || "").slice(0, 200);
    if (el.type === "checkbox" || el.type === "radio") item.checked = !!el.checked;
    const expanded = el.getAttribute("aria-expanded");
    if (expanded !== null) item.expanded = expanded;
    elements.push(item);
  }
  const bodyText = document.body ? String(document.body.innerText || "") : "";
  return {
    url: location.href,
    title: document.title,
    text: bodyText.replace(/\n{3,}/g, "\n\n").slice(0, 8000),
    elements: elements,
    total: total,
    truncated: total > elements.length || bodyText.length > 8000
  };
})()`

func snapshotExpression(maxElements int) string {
	return fmt.Sprintf(snapshotScript, maxElements)
}

func elementLookupExpression(ref, selector string) (string, error) {
	if ref != "" {
		if !computerRefPattern.MatchString(ref) {
			return "", fmt.Errorf("invalid element ref %q", ref)
		}
		return `document.querySelector('[data-computer-ref="` + ref + `"]')`, nil
	}
	if selector != "" {
		encoded, err := json.Marshal(selector)
		if err != nil {
			return "", err
		}
		return "document.querySelector(" + string(encoded) + ")", nil
	}
	return "", fmt.Errorf("ref or selector is required")
}

func formatSnapshot(snapshot pageSnapshot) string {
	var builder strings.Builder
	fmt.Fprintf(&builder, "URL: %s\nTitle: %s\n", snapshot.URL, snapshot.Title)
	if text := strings.TrimSpace(snapshot.Text); text != "" {
		builder.WriteString("\nPage text:\n")
		builder.WriteString(truncateUTF8(text, 8000))
		builder.WriteString("\n")
	}
	builder.WriteString("\nInteractive elements:\n")
	if len(snapshot.Elements) == 0 {
		builder.WriteString("(none)\n")
	}
	for _, element := range snapshot.Elements {
		fmt.Fprintf(&builder, "[%s] %s", element.Ref, element.Tag)
		if element.Type != "" {
			fmt.Fprintf(&builder, "[type=%s]", element.Type)
		}
		if element.Role != "" {
			fmt.Fprintf(&builder, " role=%s", element.Role)
		}
		if element.Name != "" {
			fmt.Fprintf(&builder, " %q", truncateUTF8(element.Name, 100))
		}
		fmt.Fprintf(&builder, " at (%d,%d)", element.X, element.Y)
		if element.Value != "" {
			fmt.Fprintf(&builder, " value=%q", truncateUTF8(element.Value, 100))
		}
		if element.Href != "" {
			fmt.Fprintf(&builder, " href=%q", truncateUTF8(element.Href, 160))
		}
		if element.Checked != nil {
			fmt.Fprintf(&builder, " checked=%t", *element.Checked)
		}
		if element.Disabled {
			builder.WriteString(" disabled")
		}
		if element.Expanded != "" {
			fmt.Fprintf(&builder, " expanded=%s", element.Expanded)
		}
		builder.WriteByte('\n')
	}
	if snapshot.Truncated {
		builder.WriteString("(snapshot truncated; take another snapshot after scrolling)\n")
	}
	return builder.String()
}

func truncateUTF8(value string, limit int) string {
	if limit <= 0 || len(value) <= limit {
		return value
	}
	value = value[:limit]
	for len(value) > 0 && !utf8.ValidString(value) {
		value = value[:len(value)-1]
	}
	return value + "..."
}
