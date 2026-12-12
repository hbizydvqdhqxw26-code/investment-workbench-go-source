package contracts

import _ "embed"

// PacketSchema is the C06 schema shared by the desktop and standalone clients.
//go:embed packet.schema.json
var PacketSchema string
