import { ContextConsumer, LitElement } from "./lit.js";
import { bridgeContext } from "./context.js";

// PluginElement is the platform contract for plugin UI components. The shell
// only relies on setData/runCommand/resync, so plain custom elements remain
// valid; Lit components extend this class to receive the bridge service.
export class PluginElement extends LitElement {
	active = true;

	#bridgeConsumer = new ContextConsumer(this, {
		context: bridgeContext,
		subscribe: true,
		callback: () => this.requestUpdate(),
	});

	get bridge() {
		return this.#bridgeConsumer.value ?? globalThis.LiteHarness ?? null;
	}

	setData(_state) {}

	runCommand(_command, _payload) {}

	async resync() {}
}
