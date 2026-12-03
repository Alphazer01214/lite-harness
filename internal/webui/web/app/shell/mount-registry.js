export class MountRegistry {
	#elements = new Map();

	set(key, element) {
		this.#elements.set(key, element);
	}

	get(key) {
		return this.#elements.get(key) || null;
	}

	delete(key) {
		this.#elements.delete(key);
	}

	entries() {
		return [...this.#elements.entries()];
	}
}
