package lsp

// Document is the session's current full-text snapshot for an open document.
type Document struct {
	URI        string
	LanguageID string
	Version    int
	Text       string
}
