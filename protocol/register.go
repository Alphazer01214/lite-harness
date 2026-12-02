package protocol

// host.register handler kinds. A provide entry claims the route; a consume
// entry joins the request pipeline without claiming it. An entry without kind
// is a provider.
const (
	RegisterKindProvide = "provide"
	RegisterKindConsume = "consume"
)
