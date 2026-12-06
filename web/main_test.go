package web

import (
	"os"
	"testing"
)

// Os testes nunca usam a IA do Brachidium baixada no computador (Granite):
// ficariam lentos e com respostas que mudam. Quem testa a IA local aponta
// BRACH_IA_LOCAL para outra pasta no próprio teste.
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "brach-sem-ia-")
	if err == nil {
		os.Setenv("BRACH_IA_LOCAL", dir)
	}
	code := m.Run()
	if dir != "" {
		os.RemoveAll(dir)
	}
	os.Exit(code)
}
