import { tr } from "./i18n.js";
import { el } from "./dom.js";

const INLINE_PATTERN = /(!\[([^\]]*)\]\((https?:\/\/[^\s)]+)\)|\*\*[^*]+\*\*|`[^`\n]+`|\[([^\]]+)\]\((https?:\/\/[^\s)]+)\))/g;

function addText(parent, text) {
	if (text) parent.append(document.createTextNode(text));
}

async function copyText(text) {
	if (navigator.clipboard?.writeText) {
		try {
			await navigator.clipboard.writeText(text);
			return true;
		} catch {
			// 剪贴板权限被拒绝时退回 execCommand。
		}
	}
	const textarea = document.createElement("textarea");
	textarea.value = text;
	textarea.setAttribute("readonly", "");
	textarea.style.position = "fixed";
	textarea.style.opacity = "0";
	document.body.append(textarea);
	textarea.select();
	const copied = document.execCommand("copy");
	textarea.remove();
	return copied;
}

function appendInline(parent, text) {
	let last = 0;
	for (const match of text.matchAll(INLINE_PATTERN)) {
		addText(parent, text.slice(last, match.index));
		const token = match[0];
		if (token.startsWith("![")) {
			const img = el("img", {
				class: "md-inline-image",
				src: match[3],
				alt: match[2] || "",
				loading: "lazy",
			});
			parent.append(img);
		} else if (token.startsWith("**")) {
			parent.append(el("strong", { text: token.slice(2, -2) }));
		} else if (token.startsWith("`")) {
			parent.append(el("code", { class: "md-inline", text: token.slice(1, -1) }));
		} else {
			parent.append(el("a", {
				href: match[5],
				target: "_blank",
				rel: "noreferrer noopener",
				text: match[4],
			}));
		}
		last = match.index + token.length;
	}
	addText(parent, text.slice(last));
}

function isBlockStart(line) {
	return /^```/.test(line)
		|| /^#{1,4}\s+/.test(line)
		|| /^\s*[-*]\s+/.test(line)
		|| /^\s*\d+[.)]\s+/.test(line)
		|| /^\s*>\s?/.test(line)
		|| /^\s*\|.*\|\s*$/.test(line)
		|| /^!\[[^\]]*\]\(https?:\/\//.test(line.trim());
}

const LIST_ITEM = /^(\s*)([-*]|\d+[.)])\s+(.*)$/;

function parseList(lines, start, ordered) {
	const list = el(ordered ? "ol" : "ul", { class: "md-list" });
	let index = start;
	let baseIndent = -1;
	let item = null;

	const readItem = (line) => {
		const match = line.match(LIST_ITEM);
		if (!match) return null;
		return { indent: match[1].length, ordered: /^\d/.test(match[2]), text: match[3] };
	};

	while (index < lines.length) {
		const line = lines[index];
		const entry = readItem(line);
		if (entry && entry.ordered === ordered) {
			if (baseIndent < 0) baseIndent = entry.indent;
			if (entry.indent <= baseIndent) {
				item = el("li");
				appendInline(item, entry.text);
				list.append(item);
				index += 1;
				continue;
			}
		}
		if (!item) break;
		if (!line.trim()) {
			let look = index;
			while (look < lines.length && !lines[look].trim()) look += 1;
			if (look >= lines.length) break;
			const nextEntry = readItem(lines[look]);
			if (nextEntry && nextEntry.ordered === ordered && nextEntry.indent <= baseIndent) {
				index = look;
				continue;
			}
			if (/^\s{2,}\S/.test(lines[look])) {
				item.append(document.createTextNode("\n"));
				index += 1;
				continue;
			}
			break;
		}
		if (/^\s{2,}\S/.test(line)) {
			item.append(document.createTextNode("\n"));
			appendInline(item, line.trim());
			index += 1;
			continue;
		}
		break;
	}
	return { node: list, next: index };
}

function splitRow(line) {
	let text = line.trim();
	if (text.startsWith("|")) text = text.slice(1);
	if (text.endsWith("|")) text = text.slice(0, -1);
	return text.split("|").map((cell) => cell.trim());
}

function isTableSeparator(line) {
	const text = line.trim();
	if (!text.includes("-") || !text.includes("|")) return false;
	return /^\|?[\s:|-]+\|[\s:|-]*$/.test(text);
}

function parseTable(lines, start) {
	const header = splitRow(lines[start]);
	const aligns = splitRow(lines[start + 1]).map((cell) => {
		const left = cell.startsWith(":");
		const right = cell.endsWith(":");
		if (left && right) return "center";
		if (right) return "right";
		return "";
	});
	const table = el("table", { class: "md-table" });
	const thead = el("thead");
	const headRow = el("tr");
	header.forEach((cell, index) => {
		const th = el("th");
		if (aligns[index]) th.style.textAlign = aligns[index];
		appendInline(th, cell);
		headRow.append(th);
	});
	thead.append(headRow);
	table.append(thead);
	const tbody = el("tbody");
	let index = start + 2;
	while (index < lines.length) {
		const line = lines[index];
		if (!line.trim() || (!line.includes("|") && !line.trim().startsWith("|"))) break;
		const cells = splitRow(line);
		const row = el("tr");
		for (let column = 0; column < Math.max(cells.length, header.length); column += 1) {
			const td = el("td");
			if (aligns[column]) td.style.textAlign = aligns[column];
			appendInline(td, cells[column] ?? "");
			row.append(td);
		}
		tbody.append(row);
		index += 1;
	}
	table.append(tbody);
	const wrap = el("div", { class: "md-table-wrap" });
	wrap.append(table);
	return { node: wrap, next: index };
}

function codeBlock(language, code) {
	const pre = el("pre", { class: "md-code" });
	const head = el("div", { class: "md-code-head" });
	head.append(el("span", { class: "md-code-lang", text: language || "text" }));
	const button = el("button", {
		class: "md-copy",
		type: "button",
		title: tr("复制代码", "Copy code"),
		text: tr("复制", "Copy"),
	});
	button.addEventListener("click", async () => {
		const ok = await copyText(code);
		button.textContent = ok ? tr("已复制", "Copied") : tr("复制失败", "Copy failed");
		setTimeout(() => {
			button.textContent = tr("复制", "Copy");
		}, 1200);
	});
	head.append(button);
	pre.append(head, el("code", { text: code }));
	return pre;
}

export function renderMarkdown(text) {
	const fragment = document.createDocumentFragment();
	const lines = String(text || "").replace(/\r\n?/g, "\n").split("\n");
	let index = 0;

	while (index < lines.length) {
		const line = lines[index];
		if (!line.trim()) {
			index += 1;
			continue;
		}

		const fence = line.match(/^```(.*)$/);
		if (fence) {
			const language = fence[1].trim();
			const code = [];
			index += 1;
			while (index < lines.length && !/^```/.test(lines[index])) {
				code.push(lines[index]);
				index += 1;
			}
			if (index < lines.length) index += 1;
			fragment.append(codeBlock(language, code.join("\n")));
			continue;
		}

		const heading = line.match(/^(#{1,4})\s+(.*)$/);
		if (heading) {
			const level = Math.min(heading[1].length + 2, 6);
			const node = el(`h${level}`, { class: "md-heading" });
			appendInline(node, heading[2]);
			fragment.append(node);
			index += 1;
			continue;
		}

		const blockImage = line.trim().match(/^!\[([^\]]*)\]\((https?:\/\/[^\s)]+)\)$/);
		if (blockImage) {
			const figure = el("figure", { class: "md-image" });
			figure.append(el("img", {
				src: blockImage[2],
				alt: blockImage[1] || "",
				loading: "lazy",
			}));
			if (blockImage[1]) figure.append(el("figcaption", { text: blockImage[1] }));
			fragment.append(figure);
			index += 1;
			continue;
		}

		if (line.includes("|") && index + 1 < lines.length && isTableSeparator(lines[index + 1])) {
			const { node, next } = parseTable(lines, index);
			fragment.append(node);
			index = next;
			continue;
		}

		if (/^\s*[-*]\s+/.test(line)) {
			const { node, next } = parseList(lines, index, false);
			fragment.append(node);
			index = next;
			continue;
		}

		if (/^\s*\d+[.)]\s+/.test(line)) {
			const { node, next } = parseList(lines, index, true);
			fragment.append(node);
			index = next;
			continue;
		}

		if (/^\s*>\s?/.test(line)) {
			const quote = el("blockquote", { class: "md-quote" });
			const buffer = [];
			while (index < lines.length && /^\s*>\s?/.test(lines[index])) {
				buffer.push(lines[index].replace(/^\s*>\s?/, ""));
				index += 1;
			}
			appendInline(quote, buffer.join("\n"));
			fragment.append(quote);
			continue;
		}

		const paragraph = [];
		while (index < lines.length) {
			const next = lines[index];
			if (!next.trim() || isBlockStart(next)) break;
			paragraph.push(next);
			index += 1;
		}
		if (paragraph.length === 0) {
			// 防御：块起始判断和当前分支矛盾时避免死循环。
			paragraph.push(line);
			index += 1;
		}
		const node = el("p", { class: "md-p" });
		appendInline(node, paragraph.join("\n"));
		fragment.append(node);
	}

	return fragment;
}
