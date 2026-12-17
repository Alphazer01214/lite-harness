// The facade keeps the pre-Lit plugin contract working: self-built plugin UIs
// keep using window.LiteHarness while platform components consume the same
// client through Lit context.
export function installFacade(client) {
	globalThis.LiteHarness = {
		call: (...args) => client.call(...args),
		pickDirectory: (...args) => client.pickDirectory(...args),
		listCalls: (...args) => client.listCalls(...args),
		watchCall: (...args) => client.watchCall(...args),
		setCallDetail: (...args) => client.setCallDetail(...args),
		onUI: (handler) => client.onUI(handler),
		onCall: (handler) => client.onCall(handler),
		onDiagnostic: (handler) => client.onDiagnostic(handler),
		onStatus: (handler) => client.onStatus(handler),
		onResync: (handler) => client.onResync(handler),
		closeUI: () => client.close(),
	};
}
