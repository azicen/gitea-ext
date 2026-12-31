package deploy

import _ "embed"

// EmbedJS is the client-side glue script injected into Gitea pages.
//
//go:embed gitea-ext-embed.js
var EmbedJS []byte
