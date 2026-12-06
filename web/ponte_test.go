package web

import (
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
)

const sitePonte = `<!doctype html><html><body>
<brachidium tipo="ponte" nome="Baía Azul Autopeças" nome-zh="蓝湾汽车零部件" cidade="Camaçari" whatsapp="(71) 99999-0000">Vagas na fábrica.</brachidium>
</body></html>`

func newTCPonte(t *testing.T) *tc {
	dir := t.TempDir()
	file := filepath.Join(dir, "index.html")
	os.WriteFile(file, []byte(sitePonte), 0o644)
	t.Setenv("BRACH_IA_LOCAL", t.TempDir()) // sem IA de verdade nos testes
	s, err := New(Options{SiteFile: file, Log: io.Discard})
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(s)
	t.Cleanup(ts.Close)
	jar, _ := cookiejar.New(nil)
	return &tc{t: t, srv: ts, dir: dir, c: &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
}

var (
	reForm   = regexp.MustCompile(`(?s)<form[^>]*>.*?</form>`)
	reFormID = regexp.MustCompile(`name="_brach_form" value="(\d+)"`)
	reCod    = regexp.MustCompile(`/candidatura/([A-Za-z0-9]+)`)
)

// formCom devolve o número do formulário cujo HTML tem todos os trechos.
func formCom(t *testing.T, body string, trechos ...string) string {
	t.Helper()
	for _, f := range reForm.FindAllString(body, -1) {
		ok := true
		for _, x := range trechos {
			ok = ok && strings.Contains(f, x)
		}
		if m := reFormID.FindStringSubmatch(f); ok && m != nil {
			return m[1]
		}
	}
	t.Fatalf("formulário com %q não achado", trechos)
	return ""
}

// Caminho inteiro: vaga, candidatura com nota, recrutador em chinês, etapa, LGPD.
func TestPonteRecrutamento(t *testing.T) {
	c := newTCPonte(t)
	_, home, _ := c.get("/")
	must(t, home, "Baía Azul Autopeças", "蓝湾汽车零部件", "Operador(a) de produção", "生产操作工", "pessoas a contratar")

	_, vaga, _ := c.get("/vagas/tecnico-de-manutencao-eletrica")
	must(t, vaga, "电气维修技术员", "NR-10", "Enviar candidatura")
	tok := csrfRe.FindStringSubmatch(vaga)[1]
	fid := formCom(t, vaga, `name="experiencia"`)
	dados := url.Values{"_brach_form": {fid}, "_brach_csrf": {tok}, "vaga": {"tecnico-de-manutencao-eletrica"},
		"nome": {"Marina Souza"}, "telefone": {"(71) 98888-7777"}, "cidade": {"Camaçari"}, "turno": {"Qualquer turno"},
		"escolaridade": {"Técnico"}, "experiencia": {"Manutenção industrial de painéis elétricos e CLP Siemens."}, "cursos": {"NR-10"}, "aceite": {"on"}}
	code, _, h := c.post("/vagas/tecnico-de-manutencao-eletrica", dados)
	m := reCod.FindStringSubmatch(h.Get("Location"))
	if code != 303 || m == nil {
		t.Fatalf("candidatura: %d %s", code, h.Get("Location"))
	}
	_, area, _ := c.get("/candidatura/" + m[1] + "?nova=1")
	must(t, area, "Candidatura enviada", "Técnico(a) de manutenção elétrica", "Apagar meus dados")

	// mesmo telefone na mesma vaga: recusado
	_, dup, _ := c.post("/vagas/tecnico-de-manutencao-eletrica", dados)
	must(t, dup, "já se candidatou")

	// dados pessoais fora da API pública; vagas dentro
	if code, _, _ := c.get("/api/candidatos"); code == 200 {
		t.Fatal("candidatos não podem sair na API")
	}
	if code, body, _ := c.get("/api/vagas"); code != 200 || !strings.Contains(body, "Intérprete") {
		t.Fatalf("api de vagas: %d", code)
	}

	// recrutador: sem login vai para o login
	if code, _, _ := anon(c).get("/recrutador"); code != 302 && code != 303 {
		t.Fatalf("recrutador sem login: %d", code)
	}
	loginAdmin(c)
	_, quadro, _ := c.get("/recrutador")
	// nota 100: 4/4 requisitos, turno, mora perto, escolaridade
	must(t, quadro, "候选人看板", "Marina Souza", "符合 4/4 项要求", "住在附近", ">100<", "新申请", "Joana Ribeiro (exemplo)")
	_, pt, _ := c.get("/recrutador?lang=pt")
	must(t, pt, "Candidatos", "Tem 4 de 4 requisitos")

	// mover para a triagem
	var id string
	if mm := regexp.MustCompile(`id="c(\d+)"[^>]*>\s*<div[^>]*>\s*<span[^>]*>100<`).FindStringSubmatch(quadro); mm != nil {
		id = mm[1]
	} else {
		t.Fatal("cartão da Marina não achado")
	}
	tok = csrfRe.FindStringSubmatch(quadro)[1]
	fid = formCom(t, quadro, `name="id" value="`+id+`"`, `value="Triagem"`)
	if code, _, h := c.post("/recrutador", url.Values{"_brach_form": {fid}, "_brach_csrf": {tok}, "id": {id}, "para": {"Triagem"}, "lang": {"zh"}, "filtro": {""}}); code != 303 || !strings.Contains(h.Get("Location"), "#c"+id) {
		t.Fatalf("mover: %d %s", code, h.Get("Location"))
	}
	_, area, _ = anon(c).get("/candidatura/" + m[1])
	if !strings.Contains(area, `class="feito">Recebida`) || !strings.Contains(area, `class="agora">Em análise`) {
		t.Fatal("a pessoa deveria ver a etapa nova")
	}

	// sem IA: o resumo explica em chinês
	_, quadro, _ = c.get("/recrutador")
	fid = formCom(t, quadro, `name="id" value="`+id+`"`, `AI 摘要`)
	_, body, _ := c.post("/recrutador", url.Values{"_brach_form": {fid}, "_brach_csrf": {tok}, "id": {id}, "lang": {"zh"}, "filtro": {""}})
	must(t, body, "AI 未启用")

	// LGPD: a pessoa apaga os próprios dados
	a := anon(c)
	_, area, _ = a.get("/candidatura/" + m[1])
	fid = formCom(t, area, `name="codigo"`)
	tok = csrfRe.FindStringSubmatch(area)[1]
	if code, _, _ := a.post("/candidatura/"+m[1], url.Values{"_brach_form": {fid}, "_brach_csrf": {tok}, "codigo": {m[1]}}); code != 303 {
		t.Fatalf("apagar: %d", code)
	}
	if code, _, _ := a.get("/candidatura/" + m[1]); code != 404 {
		t.Fatalf("depois de apagar deveria dar 404: %d", code)
	}
}
