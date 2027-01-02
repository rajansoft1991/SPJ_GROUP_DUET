//go:build !commononly

package main

// The plug-in business modules compiled into this build. A Common-only build (go build -tags
// commononly) leaves this file out, and with it every module's code, routes, permissions and
// schema: the database then carries Common alone.
import (
	_ "spjerp/internal/cnf"        // Warehouse (CNF): principals' goods, gate passes, lifting certificates, packing slips (local draft)
	_ "spjerp/internal/pump"       // Petroleum: Fuel station (Fixed Pump and Fuel On Call)
	_ "spjerp/internal/sampleyard" // a small synthetic module, the proof that two modules run side by side
)
