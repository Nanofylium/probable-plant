package web

import (
	"bytes"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/Nanofylium/probable-plant/lang"
	"github.com/pquerna/otp/totp"
	"github.com/xuri/excelize/v2"
)

const siteDevorados = `<!doctype html><html><head><title>{{ page.title }}</title></head><body>
<conteudo nome="socios" titulo="Sócios" item="sócio">
  <label>Nome <input name="nome" required></label>
  <label>Telefone <input name="telefone"></label>
  <label>Mensalidade <input type="number" name="valor" step="0.01"></label>
</conteudo>
<page route="/" title="Início"><p>oi</p></page>
<page route="/contrato.pdf" title="Contrato"><brach>
  pdf({titulo: "Contrato de associação", subtitulo: "Associação Amigos do Bairro — Camaçari", qr: "https://exemplo.org/verificar/ABC",
       texto: "## Cláusula 1\nO sócio paga a mensalidade até o dia 10.\n- Direito a voto\n- Carteirinha digital\n**Assinado eletronicamente.**",
       tabela: [["Mês", "Valor"], ["Janeiro", "R$ 30,00"], ["Fevereiro", "R$ 30,00"]], rodape: "Amigos do Bairro", arquivo: "contrato ação.pdf"})
</brach><p>não chega aqui</p></page>
</body></html>`

func newTCDev(t *testing.T) *tc {
	dir := t.TempDir()
	file := filepath.Join(dir, "site.brach.html")
	os.WriteFile(file, []byte(siteDevorados), 0o644)
	s, err := New(Options{SiteFile: file, Log: io.Discard})
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(s)
	t.Cleanup(ts.Close)
	jar, _ := cookiejar.New(nil)
	c := &tc{t: t, srv: ts, dir: dir, c: &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
	for _, x := range []map[string]any{{"nome": "Maria", "telefone": "71999990000", "valor": 30.5}, {"nome": "=HYPERLINK(\"x\")", "telefone": "0800123", "valor": int64(25)}} {
		tb := lang.NewTable()
		for k, v := range x {
			tb.SetStr(k, v)
		}
		s.Store.Insert("socios", tb)
	}
	return c
}

func TestPDF(t *testing.T) {
	c := newTCDev(t)
	r, err := c.c.Get(c.srv.URL + "/contrato.pdf")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(r.Body)
	r.Body.Close()
	if r.StatusCode != 200 || r.Header.Get("Content-Type") != "application/pdf" || !bytes.HasPrefix(b, []byte("%PDF-")) {
		t.Fatalf("%d %s %.40q", r.StatusCode, r.Header.Get("Content-Type"), b)
	}
	if d := r.Header.Get("Content-Disposition"); d != `inline; filename="contrato-a-o.pdf"` {
		t.Fatalf("nome: %s", d)
	}
	os.WriteFile(filepath.Join(os.TempDir(), "teste-3b.pdf"), b, 0o644)
}

func TestExcel(t *testing.T) {
	c := newTCDev(t)
	loginAdmin(c)
	if code, _, _ := anon(c).get("/_admin/xlsx?c=socios"); code == 200 {
		t.Fatal("sem login não exporta")
	}
	r, err := c.c.Get(c.srv.URL + "/_admin/xlsx?c=socios")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(r.Body)
	r.Body.Close()
	f, err := excelize.OpenReader(bytes.NewReader(b))
	if err != nil {
		t.Fatalf("%d: %v", r.StatusCode, err)
	}
	rows, _ := f.GetRows("Sócios")
	if len(rows) != 3 || rows[0][2] != "Nome" {
		t.Fatalf("%v", rows)
	}
	txt := strings.Join(rows[1], "|") + "/" + strings.Join(rows[2], "|")
	for _, quer := range []string{"Maria", "71999990000", "0800123", "30.5", "=HYPERLINK"} {
		if !strings.Contains(txt, quer) {
			t.Fatalf("faltou %s em %s", quer, txt)
		}
	}
	for _, cel := range []string{"C2", "C3"} {
		if fm, _ := f.GetCellFormula("Sócios", cel); fm != "" {
			t.Fatal("texto virou fórmula")
		}
	}
	cols, _ := f.GetCols("Sócios")
	for _, col := range cols {
		if col[0] == "Telefone" {
			if strings.Join(col, ",") != "Telefone,0800123,71999990000" {
				t.Fatalf("telefone mudou: %v", col)
			}
		}
	}
}

var reSegredo = regexp.MustCompile(`<code>([A-Z2-7]+)</code>`)

func TestLoginDuasEtapas(t *testing.T) {
	c := newTCDev(t)
	tok := loginAdmin(c)
	_, pag, _ := c.get("/_admin/seguranca")
	m := reSegredo.FindStringSubmatch(pag)
	if m == nil || !strings.Contains(pag, "<svg") {
		t.Fatalf("sem QR/chave: %.400s", pag)
	}
	tok = csrfRe.FindStringSubmatch(pag)[1]
	_, body, _ := c.post("/_admin/seguranca", url.Values{"_brach_csrf": {tok}, "acao": {"ativar"}, "codigo": {"000000"}})
	if !strings.Contains(body, "Código errado") {
		t.Fatal("código errado aceito")
	}
	cod, _ := totp.GenerateCode(m[1], time.Now())
	_, body, _ = c.post("/_admin/seguranca", url.Values{"_brach_csrf": {tok}, "acao": {"ativar"}, "codigo": {cod}})
	if !strings.Contains(body, "está ligado") {
		t.Fatalf("não ligou: %.300s", body)
	}
	// novo login: senha certa sem código falha; com código (novo) entra
	a := anon(c)
	tk := a.csrf("/_admin/login")
	_, body, _ = a.post("/_admin/login", url.Values{"_brach_csrf": {tk}, "senha": {"senha-muito-boa"}})
	if !strings.Contains(body, "código de 6 dígitos") {
		t.Fatalf("entrou sem código: %.300s", body)
	}
	// o mesmo código não vale duas vezes
	_, body, _ = a.post("/_admin/login", url.Values{"_brach_csrf": {tk}, "senha": {"senha-muito-boa"}, "codigo": {cod}})
	if !strings.Contains(body, "código de 6 dígitos") {
		t.Fatal("código reaproveitado")
	}
	b := anon(c)
	tk = b.csrf("/_admin/login")
	cod2, _ := totp.GenerateCode(m[1], time.Now().Add(30*time.Second))
	if code, _, _ := b.post("/_admin/login", url.Values{"_brach_csrf": {tk}, "senha": {"senha-muito-boa"}, "codigo": {cod2}}); code != 303 {
		t.Fatalf("com código novo deveria entrar: %d", code)
	}
}
