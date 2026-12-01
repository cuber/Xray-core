package core

// ControlInstanceID identifies this instance, not its process or gRPC connection.
func (server *Instance) ControlInstanceID() string { return server.controlID }
