package main

import (
	"metasucherengine/internal/engine"
	_ "metasucherengine/internal/engine/impl"
)

// engineKeys lists the compiled engine types, used for start-up diagnostics.
func engineKeys() []string { return engine.Keys() }
