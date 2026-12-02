package main

type seamKey struct {
	Capability string `json:"capability"`
	Method     string `json:"method"`
}

var defaultSeams = []seamKey{
	{Capability: "tool", Method: "call"},
	{Capability: "file", Method: "write"},
	{Capability: "file", Method: "edit"},
	{Capability: "shell", Method: "execute"},
}
