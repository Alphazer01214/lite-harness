import { t } from "../i18n/index.js";
import { watchPreferences } from "../preferences.js";
import { LitElement, css, html } from "/platform/ui/lit.js";

const KEYBOARD_STEP_PX = 16;

export class LaResizer extends LitElement {
	constructor() {
		super();
		watchPreferences(this);
	}

	static properties = {
		side: { type: String },
		width: { type: Number },
	};

	static styles = css`
		:host {
			display: block;
			width: 5px;
			cursor: col-resize;
			background: var(--la-border);
			position: relative;
			touch-action: none;
		}
		:host(:hover),
		:host(:focus-visible) {
			background: var(--la-accent);
			outline: none;
		}
	`;

	#dragging = false;
	#startX = 0;
	#startWidth = 0;
	#onPointerDown = (event) => {
		this.#dragging = true;
		this.#startX = event.clientX ?? 0;
		this.#startWidth = this.width;
		this.setPointerCapture?.(event.pointerId);
		this.#emit(this.#startWidth, false);
	};
	#onPointerMove = (event) => {
		if (!this.#dragging) return;
		const direction = this.side === "left" ? 1 : -1;
		this.#emit(this.#startWidth + direction * ((event.clientX ?? this.#startX) - this.#startX), false);
	};
	#onPointerUp = (event) => {
		if (!this.#dragging) return;
		this.#dragging = false;
		const direction = this.side === "left" ? 1 : -1;
		this.#emit(this.#startWidth + direction * ((event.clientX ?? this.#startX) - this.#startX), true);
	};
	#onKeyDown = (event) => {
		const steps = { ArrowLeft: -1, ArrowRight: 1, ArrowDown: -1, ArrowUp: 1 };
		const step = steps[event.key];
		if (step === undefined) return;
		const sign = this.side === "left" ? step : -step;
		this.#emit(this.width + sign * KEYBOARD_STEP_PX, true);
		event.preventDefault();
	};

	#emit(width, persist) {
		this.dispatchEvent(new CustomEvent("la-resize", {
			bubbles: true,
			composed: true,
			detail: { side: this.side, width, persist },
		}));
	}

	connectedCallback() {
		super.connectedCallback();
		this.addEventListener("pointerdown", this.#onPointerDown);
		this.addEventListener("pointermove", this.#onPointerMove);
		this.addEventListener("pointerup", this.#onPointerUp);
		this.addEventListener("pointercancel", this.#onPointerUp);
		this.addEventListener("keydown", this.#onKeyDown);
	}

	disconnectedCallback() {
		this.removeEventListener("pointerdown", this.#onPointerDown);
		this.removeEventListener("pointermove", this.#onPointerMove);
		this.removeEventListener("pointerup", this.#onPointerUp);
		this.removeEventListener("pointercancel", this.#onPointerUp);
		this.removeEventListener("keydown", this.#onKeyDown);
		super.disconnectedCallback();
	}

	render() {
		return html`<span role="separator" aria-orientation="vertical" tabindex="0" aria-label=${t("resize." + this.side)}></span>`;
	}
}

customElements.define("la-resizer", LaResizer);
