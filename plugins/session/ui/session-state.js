// SessionState 是 Session UI 的唯一状态写者。
//
// 约束：
// - facts / messages 按 seq 归一化存储，重复事件天然幂等；
// - snapshot 原子替换，增量只追加，不再整页覆盖；
// - 每次会话切换/重置递增 epoch，异步响应必须携带 epoch 才能落库；
// - view 在变更后惰性重建，组件只读派生数组。
export class SessionState {
	constructor() {
		this.sessionId = "";
		this.epoch = 0;
		this.factsBySeq = new Map();
		this.messagesBySeq = new Map();
		this.factsCursor = 0;
		this.messagesCursor = 0;
		this.factsTotal = 0;
		this.messagesTotal = 0;
		this.factsHasMore = false;
		this.messagesHasMore = false;
		this.factsGap = false;
		this._factsView = null;
		this._messagesView = null;
	}

	reset(sessionId = "") {
		this.sessionId = String(sessionId || "");
		this.epoch += 1;
		this.factsBySeq = new Map();
		this.messagesBySeq = new Map();
		this.factsCursor = 0;
		this.messagesCursor = 0;
		this.factsTotal = 0;
		this.messagesTotal = 0;
		this.factsHasMore = false;
		this.messagesHasMore = false;
		this.factsGap = false;
		this._factsView = null;
		this._messagesView = null;
	}

	isCurrent(epoch, sessionId) {
		return this.epoch === epoch && this.sessionId === String(sessionId || "");
	}

	installFacts(facts = [], { total = 0, hasMore = false } = {}) {
		this.factsBySeq = new Map();
		this.factsCursor = 0;
		this.factsGap = false;
		this._factsView = null;
		for (const fact of Array.isArray(facts) ? facts : []) {
			const seq = Number(fact?.seq) || 0;
			if (seq <= 0) continue;
			this.factsBySeq.set(seq, fact);
			if (seq > this.factsCursor) this.factsCursor = seq;
		}
		this.factsTotal = Math.max(Number(total) || 0, this.factsBySeq.size);
		this.factsHasMore = Boolean(hasMore);
	}

	installMessages(messages = [], { total = 0, hasMore = false } = {}) {
		this.messagesBySeq = new Map();
		this.messagesCursor = 0;
		this._messagesView = null;
		for (const message of Array.isArray(messages) ? messages : []) {
			const seq = Number(message?.seq) || 0;
			if (seq <= 0) continue;
			this.messagesBySeq.set(seq, message);
			if (seq > this.messagesCursor) this.messagesCursor = seq;
		}
		this.messagesTotal = Math.max(Number(total) || 0, this.messagesBySeq.size);
		this.messagesHasMore = Boolean(hasMore);
	}

	mergeFacts(facts = []) {
		let added = 0;
		let gap = false;
		for (const fact of Array.isArray(facts) ? facts : []) {
			const seq = Number(fact?.seq) || 0;
			if (seq <= 0 || this.factsBySeq.has(seq)) continue;
			if (this.factsCursor > 0 && seq > this.factsCursor + 1) gap = true;
			this.factsBySeq.set(seq, fact);
			added += 1;
			if (seq > this.factsCursor) this.factsCursor = seq;
		}
		if (added > 0) this._factsView = null;
		if (gap) this.factsGap = true;
		return added;
	}

	mergeMessages(messages = []) {
		let added = 0;
		for (const message of Array.isArray(messages) ? messages : []) {
			const seq = Number(message?.seq) || 0;
			if (seq <= 0 || this.messagesBySeq.has(seq)) continue;
			this.messagesBySeq.set(seq, message);
			added += 1;
			if (seq > this.messagesCursor) this.messagesCursor = seq;
		}
		if (added > 0) this._messagesView = null;
		return added;
	}

	prependFacts(facts = []) {
		const added = this.mergeFacts(facts);
		return added;
	}

	prependMessages(messages = []) {
		const added = this.mergeMessages(messages);
		return added;
	}

	setTotals({ facts = null, messages = null } = {}) {
		if (facts !== null && Number.isFinite(Number(facts))) {
			this.factsTotal = Math.max(Number(facts) || 0, this.factsBySeq.size);
		}
		if (messages !== null && Number.isFinite(Number(messages))) {
			this.messagesTotal = Math.max(Number(messages) || 0, this.messagesBySeq.size);
		}
	}

	setHasMore({ facts = null, messages = null } = {}) {
		if (facts !== null) this.factsHasMore = Boolean(facts);
		if (messages !== null) this.messagesHasMore = Boolean(messages);
	}

	factsView() {
		if (!this._factsView) {
			this._factsView = [...this.factsBySeq.values()].sort((a, b) => (Number(a.seq) || 0) - (Number(b.seq) || 0));
		}
		return this._factsView;
	}

	messagesView() {
		if (!this._messagesView) {
			this._messagesView = [...this.messagesBySeq.values()].sort((a, b) => (Number(a.seq) || 0) - (Number(b.seq) || 0));
		}
		return this._messagesView;
	}

	// 同步到兼容旧组件的 state 视图；数组是派生结果，不再由组件直接修改。
	applyTo(target) {
		target.epoch = this.epoch;
		target.facts = this.factsView();
		target.factsTotal = this.factsTotal;
		target.factsHasMore = this.factsHasMore;
		target.messages = this.messagesView();
		target.messageCount = this.messagesTotal;
		target.messagesHasMore = this.messagesHasMore;
	}

	assertInvariants() {
		const factSeqs = [...this.factsBySeq.keys()];
		const messageSeqs = [...this.messagesBySeq.keys()];
		if (new Set(factSeqs).size !== factSeqs.length) throw new Error("duplicate fact seq");
		if (new Set(messageSeqs).size !== messageSeqs.length) throw new Error("duplicate message seq");
		if (this.factsView().length !== factSeqs.length) throw new Error("facts view size mismatch");
		if (this.messagesView().length !== messageSeqs.length) throw new Error("messages view size mismatch");
		const maxFact = factSeqs.length ? Math.max(...factSeqs) : 0;
		const maxMessage = messageSeqs.length ? Math.max(...messageSeqs) : 0;
		if (this.factsCursor < maxFact) throw new Error("facts cursor behind data");
		if (this.messagesCursor < maxMessage) throw new Error("messages cursor behind data");
		if (this.factsTotal < this.factsBySeq.size) throw new Error("facts total below loaded");
		if (this.messagesTotal < this.messagesBySeq.size) throw new Error("messages total below loaded");
	}
}

export const sessionState = new SessionState();
