package upstash

import "github.com/perylemke/kaxa/internal/sandbox"

func upstashDetailFields(b Box, url, auth string) []sandbox.Field {
	var fields []sandbox.Field
	fields = sandbox.AppendTextField(fields, "Box ID", b.ID)
	fields = sandbox.AppendTextField(fields, "Runtime", b.Runtime)
	fields = sandbox.AppendTextField(fields, "Size", b.Size)
	fields = sandbox.AppendTextField(fields, "URL", url)
	fields = sandbox.AppendTextField(fields, "Auth", auth)
	return fields
}
