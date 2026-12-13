// 仅保存待发文本。自动发送权限只属于发起请求的活动回合，刷新后必须手动恢复。
export class FollowUps {
	#storage;
	#queues = new Map();

	constructor(storage) {
		this.#storage = storage;
	}

	items(sessionId) {
		if (!sessionId) return [];
		if (!this.#queues.has(sessionId)) {
			let items = [];
			try {
				const saved = JSON.parse(this.#storage?.getItem(this.#key(sessionId)) || "[]");
				if (Array.isArray(saved)) {
					items = saved.filter(text => typeof text === "string" && text.trim()).map(text => ({ text }));
				}
			} catch {
				// 存储不可用或内容损坏时，仍可在内存中排队。
			}
			this.#queues.set(sessionId, items);
		}
		return this.#queues.get(sessionId);
	}

	add(sessionId, text) {
		this.#save(sessionId, [...this.items(sessionId), { text }]);
	}

	remove(sessionId, item) {
		const items = this.items(sessionId);
		if (!items.includes(item)) return false;
		this.#save(sessionId, items.filter(entry => entry !== item));
		return true;
	}

	clear(sessionId) {
		this.#save(sessionId, []);
		this.#queues.delete(sessionId);
	}

	#key(sessionId) {
		return "liteharness.session.follow-ups.v1." + sessionId;
	}

	#save(sessionId, items) {
		this.#queues.set(sessionId, items);
		const key = this.#key(sessionId);
		try {
			if (items.length) this.#storage?.setItem(key, JSON.stringify(items.map(item => item.text)));
			else this.#storage?.removeItem(key);
		} catch {
			// 写入超额时清掉旧副本，避免刷新后重新出现已发送的追问。
			try { this.#storage?.removeItem(key); } catch {}
		}
	}
}
