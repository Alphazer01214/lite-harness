export function el(tag, props = {}, ...children) {
	const node = document.createElement(tag);
	for (const [key, value] of Object.entries(props || {})) {
		if (value === null || value === undefined || value === false) continue;
		if (key === "class") node.className = value;
		else if (key === "text") node.textContent = String(value);
		else if (key === "dataset") Object.assign(node.dataset, value);
		else if (key === "attrs") {
			for (const [name, attrValue] of Object.entries(value)) {
				if (attrValue !== null && attrValue !== undefined && attrValue !== false) {
					node.setAttribute(name, String(attrValue));
				}
			}
		} else if (key.startsWith("on") && typeof value === "function") {
			node.addEventListener(key.slice(2).toLowerCase(), value);
		} else if (key in node) {
			node[key] = value;
		} else {
			node.setAttribute(key, String(value));
		}
	}
	for (const child of children.flat(Infinity)) {
		if (child === null || child === undefined || child === false) continue;
		node.append(child instanceof Node ? child : document.createTextNode(String(child)));
	}
	return node;
}
