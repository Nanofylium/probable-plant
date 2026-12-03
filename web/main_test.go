package web

import (
	"os"
	"testing"
)

// Os testes nunca usam a IA do Nepenthes baixada no computador (Granite):
// ficariam lentos e com respostas que mudam. Quem testa a IA local aponta
// NEP_IA_LOCAL para outra pasta no próprio teste.
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "nep-sem-ia-")
	if err == nil {
		os.Setenv("NEP_IA_LOCAL", dir)
	}
	code := m.Run()
	if dir != "" {
		os.RemoveAll(dir)
	}
	os.Exit(code)
}
