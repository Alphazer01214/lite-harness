import { t, displayField } from "../i18n/index.js";
import { watchPreferences } from "../preferences.js";
import { LitElement, css, html, repeat } from "/platform/ui/lit.js";

function isObject(value) {
	return value !== null && typeof value === "object" && !Array.isArray(value);
}

export function settingsValuesFromResponse(payload) {
	return isObject(payload?.values) ? payload.values : {};
}

export function pluginSettingsAvailability(plugin) {
	if (!plugin || plugin.missing) return { available: false, message: t("missingSettings") };
	switch (plugin.state) {
		case undefined:
		case "":
		case "active":
			return { available: true };
		case "loading":
			return { available: false, message: t("waitLoading") };
		case "stopping":
			return { available: false, message: t("waitStopping") };
		case "failed":
			return { available: false, message: t("waitFailed") };
		default:
			return { available: false, message: t("waitStart") };
	}
}

function normalizeListItem(field, rawItem) {
	const item = {};
	let hasValue = false;
	for (const itemField of Array.isArray(field.item_fields) ? field.item_fields : []) {
		const raw = rawItem?.[itemField.key];
		if (raw === null || raw === undefined || raw === "") {
			if (itemField.type === "number") item[itemField.key] = 0;
			else if (itemField.type === "boolean") item[itemField.key] = false;
			else item[itemField.key] = "";
			continue;
		}
		hasValue = true;
		if (itemField.type === "number") {
			const number = Number(raw);
			if (Number.isFinite(number)) item[itemField.key] = number;
		} else if (itemField.type === "boolean") {
			item[itemField.key] = Boolean(raw);
		} else if (itemField.type === "secret") {
			item[itemField.key] = typeof raw === "string" ? raw : "";
		} else {
			item[itemField.key] = String(raw);
		}
	}
	return hasValue ? item : null;
}

export function collectSettingsValues(schema, values) {
	const result = {};
	for (const field of Array.isArray(schema) ? schema : []) {
		const value = values?.[field.key];
		switch (field.type) {
			case "secret":
				if (typeof value === "string" && value !== "") result[field.key] = value;
				break;
			case "number":
				if (value !== "" && value !== null && value !== undefined && Number.isFinite(Number(value))) {
					result[field.key] = Number(value);
				}
				break;
			case "boolean":
				result[field.key] = Boolean(value);
				break;
			case "list": {
				if (!Array.isArray(value)) break;
				const items = [];
				for (const rawItem of value) {
					if (!isObject(rawItem)) continue;
					const item = normalizeListItem(field, rawItem);
					if (item) items.push(item);
				}
				result[field.key] = items;
				break;
			}
			default:
				if (value !== null && value !== undefined) result[field.key] = String(value);
		}
	}
	return result;
}

export class LaSettingsForm extends LitElement {
	static properties = {
		schema: { attribute: false },
		i18n: { attribute: false },
		pluginName: { type: String },
		values: { attribute: false },
		status: { attribute: false },
		busy: { type: Boolean },
	};

	static styles = css`
		:host {
			display: block;
		}
		form {
			display: flex;
			flex-direction: column;
			gap: 12px;
		}
		.fields {
			display: grid;
			grid-template-columns: repeat(2, minmax(0, 1fr));
			gap: 10px 14px;
		}
		.field {
			display: flex;
			flex-direction: column;
			gap: 4px;
			font-size: 12px;
		}
		.field-full {
			grid-column: 1 / -1;
		}
		.label {
			display: flex;
			align-items: center;
			gap: 6px;
			color: var(--la-text);
		}
		.required {
			color: var(--la-warning);
			font-size: 10px;
		}
		input,
		select {
			border: 1px solid var(--la-border);
			border-radius: 8px;
			background: var(--la-panel);
			color: var(--la-text);
			padding: 6px 8px;
			font: inherit;
		}
		input:focus-visible,
		select:focus-visible {
			outline: 2px solid var(--la-ring);
			outline-offset: 1px;
			border-color: var(--la-accent);
		}
		input[type="checkbox"] {
			width: 16px;
			height: 16px;
			accent-color: var(--la-accent);
		}
		.hint {
			color: var(--la-muted);
			font-size: 11px;
		}
		.list {
			display: flex;
			flex-direction: column;
			gap: 8px;
		}
		.list-row {
			display: grid;
			grid-template-columns: repeat(3, minmax(0, 1fr));
			gap: 8px;
			padding: 8px;
			border: 1px solid var(--la-border);
			border-radius: 6px;
			align-items: end;
		}
		.list-cell {
			display: flex;
			flex-direction: column;
			gap: 3px;
			font-size: 11px;
			color: var(--la-muted);
		}
		.list-cell.boolean {
			flex-direction: row;
			align-items: center;
			gap: 6px;
			color: var(--la-text);
		}
		.list-actions {
			display: flex;
			justify-content: flex-end;
			grid-column: -2 / -1;
		}
		button {
			border: 1px solid var(--la-border);
			border-radius: 6px;
			background: var(--la-panel);
			color: var(--la-text);
			padding: 4px 10px;
			font: inherit;
			cursor: pointer;
		}
		button:disabled {
			opacity: 0.5;
			cursor: default;
		}
		.actions {
			display: flex;
			align-items: center;
			justify-content: space-between;
			gap: 12px;
		}
		.status {
			font-size: 12px;
			color: var(--la-muted);
		}
		.status-success {
			color: var(--la-success);
		}
		.status-error {
			color: var(--la-danger);
		}
		.status-info {
			color: var(--la-muted);
		}
	`;

	#draft = {};

	constructor() {
		super();
		watchPreferences(this);
		this.schema = [];
		this.pluginName = "";
		this.values = {};
		this.status = { message: "", kind: "info" };
		this.busy = false;
	}

	willUpdate(changed) {
		if (changed.has("values") || changed.has("schema")) {
			this.#resetDraft();
		}
	}

	#resetDraft() {
		const values = isObject(this.values) ? this.values : {};
		const draft = {};
		for (const field of Array.isArray(this.schema) ? this.schema : []) {
			if (field.type === "list") {
				draft[field.key] = Array.isArray(values[field.key])
					? values[field.key].map((item) => ({ ...item }))
					: [];
				continue;
			}
			if (field.type === "boolean") {
				draft[field.key] = Boolean(values[field.key]);
				continue;
			}
			if (field.type === "secret") {
				draft[field.key] = "";
				continue;
			}
			const value = values[field.key];
			draft[field.key] = value === null || value === undefined ? "" : String(value);
		}
		this.#draft = draft;
	}

	#options(field) {
		if (!field.options_from) {
			return (Array.isArray(field.options) ? field.options : [])
				.map((option) => ({ value: String(option?.value ?? ""), label: String(option?.label || option?.value || "") }))
				.filter((option) => option.value);
		}
		const valueKey = field.option_value || "id";
		const labelKey = field.option_label || "label";
		const list = Array.isArray(this.#draft[field.options_from]) ? this.#draft[field.options_from] : [];
		return list
			.map((item) => ({ value: String(item?.[valueKey] ?? ""), label: String(item?.[labelKey] || item?.[valueKey] || "") }))
			.filter((option) => option.value);
	}

	#setValue(key, value) {
		this.#draft = { ...this.#draft, [key]: value };
		this.requestUpdate();
	}

	#setListItem(field, index, itemKey, value) {
		const items = Array.isArray(this.#draft[field.key]) ? [...this.#draft[field.key]] : [];
		items[index] = { ...(items[index] || {}), [itemKey]: value };
		this.#draft = { ...this.#draft, [field.key]: items };
		this.requestUpdate();
	}

	#addListItem(field) {
		const items = Array.isArray(this.#draft[field.key]) ? [...this.#draft[field.key]] : [];
		items.push({});
		this.#draft = { ...this.#draft, [field.key]: items };
		this.requestUpdate();
	}

	#removeListItem(field, index) {
		const items = Array.isArray(this.#draft[field.key]) ? [...this.#draft[field.key]] : [];
		items.splice(index, 1);
		this.#draft = { ...this.#draft, [field.key]: items };
		this.requestUpdate();
	}

	#submit(event) {
		event.preventDefault();
		this.dispatchEvent(new CustomEvent("la-settings-save", {
			bubbles: true,
			composed: true,
			detail: { values: collectSettingsValues(this.schema, this.#draft) },
		}));
	}

	#secretPlaceholder(value) {
		const configured = Boolean(value?.configured || (typeof value === "string" && value !== ""));
		return configured ? t("configured") : t("notConfigured");
	}

	#renderField(field) {
		const id = `${this.pluginName || "plugin"}-${field.key}`;
		if (field.type === "list") {
			const items = Array.isArray(this.#draft[field.key]) ? this.#draft[field.key] : [];
			return html`
				<div class="field field-full">
					<label class="label" for=${id}>${field.label || field.key}${field.required ? html`<span class="required">${t("required")}</span>` : null}</label>
					${field.description ? html`<span class="hint">${field.description}</span>` : null}
					<div class="list">
						${items.map((item, index) => this.#renderListRow(field, item, index))}
						${items.length === 0 ? html`<span class="hint">${t("noItems")}</span>` : null}
					</div>
					<div><button type="button" @click=${() => this.#addListItem(field)}>${t("add")}</button></div>
				</div>
			`;
		}
		if (field.type === "select") {
			const options = this.#options(field);
			return html`
				<div class="field">
					<label class="label" for=${id}>${field.label || field.key}${field.required ? html`<span class="required">${t("required")}</span>` : null}</label>
					<select id=${id} .value=${this.#draft[field.key] ?? ""} ?disabled=${options.length === 0} @change=${(event) => this.#setValue(field.key, event.target.value)}>
						${options.length === 0 ? html`<option value="">${t("noOptions")}</option>` : null}
						${options.map((option) => html`<option value=${option.value} ?selected=${String(this.#draft[field.key] ?? "") === option.value}>${option.label}</option>`)}
					</select>
					${field.description ? html`<span class="hint">${field.description}</span>` : null}
				</div>
			`;
		}
		if (field.type === "boolean") {
			return html`
				<div class="field">
					<label class="label" for=${id}>
						<input id=${id} type="checkbox" .checked=${Boolean(this.#draft[field.key])} @change=${(event) => this.#setValue(field.key, event.target.checked)}>
						${field.label || field.key}
					</label>
					${field.description ? html`<span class="hint">${field.description}</span>` : null}
				</div>
			`;
		}
		const type = field.type === "number" ? "number" : field.type === "secret" ? "password" : "text";
		const value = field.type === "secret" ? "" : (this.#draft[field.key] ?? "");
		return html`
			<div class="field">
				<label class="label" for=${id}>${field.label || field.key}${field.required ? html`<span class="required">${t("required")}</span>` : null}</label>
				<input
					id=${id}
					type=${type}
					autocomplete=${field.type === "secret" ? "new-password" : "off"}
					.value=${value}
					placeholder=${field.type === "secret" ? this.#secretPlaceholder(this.values?.[field.key]) : ""}
					@input=${(event) => this.#setValue(field.key, event.target.value)}
				>
				${field.description ? html`<span class="hint">${field.description}</span>` : null}
			</div>
		`;
	}

	#renderListRow(field, item, index) {
		const itemFields = Array.isArray(field.item_fields) ? field.item_fields : [];
		return html`
			<div class="list-row">
				${itemFields.map((itemField) => {
					const key = `${this.pluginName}-${field.key}-${index}-${itemField.key}`;
					const value = item?.[itemField.key];
					if (itemField.type === "boolean") {
						return html`
							<label class="list-cell boolean">
								<input type="checkbox" ?checked=${Boolean(value)} @change=${(event) => this.#setListItem(field, index, itemField.key, event.target.checked)}>
								${itemField.label || itemField.key}
							</label>
						`;
					}
					if (itemField.type === "select") {
						const options = (Array.isArray(itemField.options) ? itemField.options : [])
							.map((option) => ({ value: String(option?.value ?? ""), label: String(option?.label || option?.value || "") }))
							.filter((option) => option.value);
						return html`
							<label class="list-cell">
								${itemField.label || itemField.key}
								<select .value=${value === null || value === undefined ? "" : String(value)} @change=${(event) => this.#setListItem(field, index, itemField.key, event.target.value)}>
									<option value="">${t("choose")}</option>
									${options.map((option) => html`<option value=${option.value} ?selected=${String(value ?? "") === option.value}>${option.label}</option>`)}
								</select>
							</label>
						`;
					}
					const type = itemField.type === "number" ? "number" : itemField.type === "secret" ? "password" : "text";
					return html`
						<label class="list-cell">
							${itemField.label || itemField.key}${itemField.required ? html`<span class="required">${t("required")}</span>` : null}
							<input
								id=${key}
								type=${type}
								autocomplete=${itemField.type === "secret" ? "new-password" : "off"}
								.value=${itemField.type === "secret" ? "" : (value === null || value === undefined ? "" : String(value))}
								placeholder=${itemField.type === "secret" ? this.#secretPlaceholder(value) : ""}
								min=${itemField.min !== undefined ? String(itemField.min) : ""}
								step=${itemField.step !== undefined ? String(itemField.step) : ""}
								@input=${(event) => this.#setListItem(field, index, itemField.key, event.target.value)}
							>
						</label>
					`;
				})}
				<div class="list-actions">
					<button type="button" @click=${() => this.#removeListItem(field, index)}>${t("delete")}</button>
				</div>
			</div>
		`;
	}

	render() {
		const schema = Array.isArray(this.schema) ? this.schema : [];
		const status = this.status || { message: "", kind: "info" };
		if (schema.length === 0) {
			return html`<p class="hint">${t("noSettings")}</p>`;
		}
		return html`
			<form @submit=${(event) => this.#submit(event)}>
				<div class="fields">
					${repeat(schema, (field) => field.key, (field) => this.#renderField(displayField(this.i18n, field)))}
				</div>
				<div class="actions">
					<span class=${`status status-${status.kind || "info"}`}>${status.key ? t(status.key) : status.message || ""}</span>
					<button type="submit" ?disabled=${this.busy}>${this.busy ? t("saving") : t("save")}</button>
				</div>
			</form>
		`;
	}
}

customElements.define("la-settings-form", LaSettingsForm);
