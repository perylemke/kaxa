package upstash

import "github.com/perylemke/kaxa/internal/sandbox"

func upstashDetailFields(b Box) []sandbox.Field {
	var fields []sandbox.Field
	fields = sandbox.AppendTextField(fields, "Box ID", b.ID)
	fields = sandbox.AppendTextField(fields, "Runtime", b.Runtime)
	fields = sandbox.AppendTextField(fields, "Size", b.Size)
	return fields
}
