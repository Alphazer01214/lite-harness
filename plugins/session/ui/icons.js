const NS = "http://www.w3.org/2000/svg";

const PATHS = {
	plus: ["M8 2.5v11", "M2.5 8h11"],
	search: ["M7 12.2a5.2 5.2 0 1 0 0-10.4 5.2 5.2 0 0 0 0 10.4Z", "M10.9 10.9l3.1 3.1"],
	bookmark: ["M4 2.5h8v11l-4-2.6-4 2.6Z"],
	edit: ["M10.6 2.6l2.8 2.8", "M12.2 4.2L5 11.4 2.5 13.5l2.1-2.5 7.2-7.2Z"],
	trash: ["M2.8 4.2h10.4", "M6 4.2V2.8h4v1.4", "M4.4 4.2l.7 9h5.8l.7-9", "M6.6 7v4.2", "M9.4 7v4.2"],
	send: ["M8 13V3", "M3.8 7.2L8 3l4.2 4.2"],
	stop: ["M4.6 4.6h6.8v6.8H4.6Z"],
	refresh: ["M13 8a5 5 0 1 1-1.6-3.7", "M13.2 2.8v3.1H10"],
	closeAll: ["M1.5 5v8a1.5 1.5 0 0 0 1.5 1.5h8", "M5.5 1.5h8a1 1 0 0 1 1 1v8a1 1 0 0 1-1 1h-8a1 1 0 0 1-1-1v-8a1 1 0 0 1 1-1Z", "M7.5 4.5l4 4m0-4-4 4"],
	x: ["M3.5 3.5l9 9", "M12.5 3.5l-9 9"],
	chevron: ["M6 3.5L10.5 8 6 12.5"],
	arrowDown: ["M8 3v10", "M4 9l4 4 4-4"],
	folder: ["M2.5 4.2h4l1.2 1.5h5.8v7.1h-11Z"],
	sliders: ["M3 4h10", "M3 8h10", "M3 12h10", "M5.8 2.8v2.4", "M9.4 6.8v2.4", "M6.8 10.8v2.4"],
	rewind: ["M13.4 8a5.4 5.4 0 1 1-1.8-4", "M13.6 2.6v3.2h-3.2"],
	fork: ["M4.5 6.1v4", "M11.4 7.3c0 2.1-1.6 3.2-3.6 3.2H4.5", "M3.4 2.4h2.2v2.2H3.4Z", "M3.4 11.4h2.2v2.2H3.4Z", "M10.4 4.6h2.2v2.2h-2.2Z"],
	tool: ["M9.9 2.8a3.3 3.3 0 0 0-4.3 4L2.8 9.6a1.7 1.7 0 0 0 2.4 2.4l2.8-2.8a3.3 3.3 0 0 0 4-4.3L10 6.8 7.9 4.7l2-1.9Z"],
	terminal: ["M2.6 3.5h10.8v9H2.6Z", "M5 6.2l2 1.9-2 1.9", "M8.6 10.2h2.8"],
	file: ["M4 2.5h4.6L12 5.9v7.6H4Z", "M8.4 2.7v3.3H11.7"],
	code: ["M5.8 4.6 3 8l2.8 3.4", "M10.2 4.6 13 8l-2.8 3.4"],
	book: ["M8 3.4c-1.6-1-3.4-1.2-5.2-.8v9.2c1.8-.4 3.6-.2 5.2.8 1.6-1 3.4-1.2 5.2-.8V2.6c-1.8-.4-3.6-.2-5.2.8Z", "M8 3.4v9.2"],
	image: ["M2.8 3.2h10.4v9.6H2.8Z", "M2.8 10.6 6.2 7.2l2.7 2.7 1.5-1.5 2.8 2.6", "M10.8 5.6h.01"],
	check: ["M3.4 8.4 6.4 11.4 12.6 4.6"],
	alert: ["M8 3.2v5.2", "M8 11.4h.01"],
	dot: ["M8 5.2a2.8 2.8 0 1 0 0 5.6 2.8 2.8 0 0 0 0-5.6Z"],
};

export function icon(name, size = 16, strokeWidth = 1.4) {
	const svg = document.createElementNS(NS, "svg");
	svg.setAttribute("viewBox", "0 0 16 16");
	svg.setAttribute("width", String(size));
	svg.setAttribute("height", String(size));
	svg.setAttribute("fill", "none");
	svg.setAttribute("stroke", "currentColor");
	svg.setAttribute("stroke-width", String(strokeWidth));
	svg.setAttribute("stroke-linecap", "round");
	svg.setAttribute("stroke-linejoin", "round");
	svg.setAttribute("aria-hidden", "true");
	for (const d of PATHS[name] || []) {
		const path = document.createElementNS(NS, "path");
		path.setAttribute("d", d);
		svg.append(path);
	}
	return svg;
}
