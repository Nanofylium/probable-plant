package web

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Nanofylium/probable-plant/lang"
	"github.com/Nanofylium/probable-plant/legado"
)

// Sites, bancos e rotas feitos antes da troca de nome continuam funcionando.
func TestSiteAntigoContinuaAbrindo(t *testing.T) {
	v := legado.NomeCurto()
	src := `<!doctype html><html><head><title>Velho</title></head><body>
<` + v + `-config tema="x" cor="#1d4ed8"></` + v + `-config>
<` + v + `>
let x = 2 + 3
</` + v + `>
<page route="/" title="Início"><h1>Total {{ x }}</h1><p ` + v + `-anim="subir">oi</p></page></body></html>`
	c, s := newTCSite(t, src)
	_, body, _ := c.get("/")
	must(t, body, "Total 5", "/_brach/tema.css", "--brach-cor:#1d4ed8")
	if code, _, _ := c.get(legado.Rota + "tema.css"); code != 200 {
		t.Fatalf("rota antiga: %d", code)
	}
	// banco antigo vira brach.db sozinho
	s.Store.Insert("notas", mustTable(t, `{"t": 1}`))
	dir := filepath.Join(c.dir, "velho")
	os.MkdirAll(dir, 0o750)
	b, _ := os.ReadFile(s.Store.Arquivo())
	os.WriteFile(filepath.Join(dir, legado.Banco), b, 0o600)
	st, err := OpenStore(dir)
	if err != nil || st.Count("notas") != 1 || !strings.HasSuffix(st.Arquivo(), "brach.db") {
		t.Fatalf("banco antigo: %v %d", err, st.Count("notas"))
	}
}

func mustTable(t *testing.T, j string) *lang.Table {
	v, err := lang.FromJSON(j)
	if err != nil {
		t.Fatal(err)
	}
	return v.(*lang.Table)
}
