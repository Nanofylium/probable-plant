// Package devorar é a IA que "devora" projetos do GitHub: baixa o
// repositório, confere a licença, faz o inventário (linguagens, linhas,
// dependências, pontos de entrada) e escreve a digestão — o crédito aos
// autores, a licença original e um mapa do que dá para aproveitar no
// 3-Brachidium (ex-Nepenthes). Com IA (Qwen pela chave, ou a IA local),
// o mapa é escrito por ela; sem IA, por regras.
//
// Regra de ouro: o código só é copiado quando a licença permite uso
// comercial sem exigir que o 3-Brachidium inteiro mude de licença (MIT,
// BSD, Apache, ISC...). GPL, AGPL, licenças "source available" e
// repositórios sem licença viram só estudo: ideias, nunca código.
package devorar

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode/utf8"
)

// Endereços do GitHub (trocados nos testes).
var (
	APIURL      = "https://api.github.com"
	CodeloadURL = "https://codeload.github.com"
	Cliente     = &http.Client{Timeout: 3 * time.Minute}
)

const (
	maxTarball = 80 << 20 // 80 MB compactado
	maxArquivo = 1 << 20  // arquivos maiores que 1 MB não entram (binários, dados)
	maxFonte   = 40 << 20 // no máximo 40 MB de código copiado
	maxReadme  = 6000
)

// Situação da licença.
const (
	Livre  = "livre"  // pode copiar o código, com crédito
	Fraca  = "fraca"  // copyleft por arquivo (MPL, LGPL): só como módulo separado; aqui, só estudo
	Estudo = "estudo" // GPL, AGPL, sem licença...: só ideias
)

var permissivas = map[string]bool{
	"MIT": true, "MIT-0": true, "BSD-2-Clause": true, "BSD-3-Clause": true, "0BSD": true, "ISC": true,
	"Apache-2.0": true, "Zlib": true, "Unlicense": true, "CC0-1.0": true, "BSL-1.0": true, "PostgreSQL": true,
	"NCSA": true, "X11": true, "Python-2.0": true, "CC-BY-4.0": true,
}
var fracas = map[string]bool{"MPL-2.0": true, "LGPL-2.1": true, "LGPL-3.0": true, "EPL-2.0": true, "CDDL-1.0": true}

// ClassificarLicenca diz o que dá para fazer com uma licença SPDX.
func ClassificarLicenca(spdx string) (string, string) {
	switch {
	case permissivas[spdx]:
		return Livre, "licença " + spdx + ": pode usar e copiar o código, inclusive para vender, mantendo o aviso de copyright"
	case fracas[spdx]:
		return Fraca, "licença " + spdx + ": exige abrir as mudanças nos arquivos dela; aqui vira estudo (ideias, sem copiar código)"
	case spdx == "" || spdx == "NOASSERTION" || spdx == "NONE":
		return Estudo, "sem licença reconhecida: por lei, todos os direitos são do autor; só estudo (ideias, sem copiar código)"
	default:
		return Estudo, "licença " + spdx + ": obrigaria o 3-Brachidium inteiro a ter a mesma licença (ou restringe o uso comercial); só estudo"
	}
}

// Repo identifica um repositório.
type Repo struct{ Dono, Nome, Ref string }

func (r Repo) String() string { return r.Dono + "/" + r.Nome }

var reAlvo = regexp.MustCompile(`^(?:https?://)?(?:www\.)?(?:github\.com/)?([A-Za-z0-9_.-]{1,100})/([A-Za-z0-9_.-]{1,100}?)(?:\.git)?(?:/tree/([^?#]+))?/?$`)

// LerAlvo aceita "dono/repo", "github.com/dono/repo" ou o link inteiro.
func LerAlvo(s string) (Repo, error) {
	m := reAlvo.FindStringSubmatch(strings.TrimSpace(s))
	if m == nil || m[1] == "." || m[1] == ".." || m[2] == "." || m[2] == ".." {
		return Repo{}, fmt.Errorf("não entendi %q: use dono/repositório ou o link do GitHub", s)
	}
	return Repo{Dono: m[1], Nome: m[2], Ref: strings.Trim(m[3], "/")}, nil
}

// Linguagem é uma linha do inventário.
type Linguagem struct {
	Nome     string `json:"nome"`
	Arquivos int    `json:"arquivos"`
	Linhas   int    `json:"linhas"`
}

// Digestao é o resultado.
type Digestao struct {
	Repo         string      `json:"repositorio"`
	Link         string      `json:"link"`
	Descricao    string      `json:"descricao"`
	Estrelas     int         `json:"estrelas"`
	Ref          string      `json:"ref"`
	Licenca      string      `json:"licenca"`
	Situacao     string      `json:"situacao"`
	Explicacao   string      `json:"explicacao"`
	Copyright    []string    `json:"copyright"`
	Linguagens   []Linguagem `json:"linguagens"`
	Arquivos     int         `json:"arquivos"`
	Linhas       int         `json:"linhas"`
	Dependencias []string    `json:"dependencias"`
	Entradas     []string    `json:"entradas"`
	TemTestes    bool        `json:"tem_testes"`
	Copiado      bool        `json:"codigo_copiado"`
	Mapa         string      `json:"mapa"`
	MapaPorIA    bool        `json:"mapa_por_ia"`
	Pasta        string      `json:"pasta"`
	Quando       string      `json:"quando"`

	readme       string
	textoLicenca string
	arquivosLua  []string
}

// Opcoes do devorar.
type Opcoes struct {
	Pasta    string // onde a digestão é escrita (uma subpasta por repositório)
	SoIdeias bool   // não copia o código mesmo com licença livre
	// IA escreve o mapa; nil (ou erro) = mapa por regras.
	IA func(ctx context.Context, sistema, pergunta string) (string, error)
	// Avisa o andamento (pode ser nil).
	Passo func(msg string)
}

// Devorar faz tudo: metadados, licença, download, inventário, digestão.
func Devorar(ctx context.Context, alvo string, o Opcoes) (*Digestao, error) {
	passo := o.Passo
	if passo == nil {
		passo = func(string) {}
	}
	r, err := LerAlvo(alvo)
	if err != nil {
		return nil, err
	}
	passo("lendo " + r.String() + " no GitHub")
	var meta struct {
		HTMLURL       string `json:"html_url"`
		Description   string `json:"description"`
		DefaultBranch string `json:"default_branch"`
		Stars         int    `json:"stargazers_count"`
		Private       bool   `json:"private"`
		License       *struct {
			SPDX string `json:"spdx_id"`
		} `json:"license"`
	}
	if err := getJSON(ctx, APIURL+"/repos/"+url.PathEscape(r.Dono)+"/"+url.PathEscape(r.Nome), &meta); err != nil {
		return nil, err
	}
	if meta.Private {
		return nil, errors.New("o repositório é privado: só devoramos projetos públicos")
	}
	d := &Digestao{Repo: r.String(), Link: meta.HTMLURL, Descricao: meta.Description, Estrelas: meta.Stars, Quando: time.Now().Format("2006-01-02 15:04")}
	if d.Link == "" {
		d.Link = "https://github.com/" + r.String()
	}
	d.Ref = r.Ref
	if d.Ref == "" {
		d.Ref = meta.DefaultBranch
	}
	if d.Ref == "" {
		d.Ref = "HEAD"
	}
	if meta.License != nil {
		d.Licenca = meta.License.SPDX
	}
	d.Situacao, d.Explicacao = ClassificarLicenca(d.Licenca)
	copiar := d.Situacao == Livre && !o.SoIdeias

	pasta := filepath.Join(o.Pasta, seguro(r.Dono)+"-"+seguro(r.Nome))
	d.Pasta = pasta
	if err := os.RemoveAll(filepath.Join(pasta, "fonte")); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(pasta, 0o755); err != nil {
		return nil, err
	}

	passo("baixando o código (" + d.Ref + ")")
	if err := d.baixar(ctx, r, pasta, copiar); err != nil {
		return nil, err
	}
	d.Copiado = copiar && d.Arquivos > 0

	passo("escrevendo o mapa do que aproveitar")
	d.Mapa = mapaPorRegras(d)
	if o.IA != nil {
		ctxIA, cancel := context.WithTimeout(ctx, 4*time.Minute)
		if m, err := o.IA(ctxIA, sistemaIA, d.pergunta()); err == nil && strings.TrimSpace(m) != "" {
			d.Mapa, d.MapaPorIA = strings.TrimSpace(m), true
		}
		cancel()
	}
	return d, d.escrever(pasta)
}

func getJSON(ctx context.Context, u string, v any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "3-Brachidium-devorar")
	if t := os.Getenv("GITHUB_TOKEN"); t != "" {
		req.Header.Set("Authorization", "Bearer "+t)
	}
	resp, err := Cliente.Do(req)
	if err != nil {
		return fmt.Errorf("sem acesso ao GitHub: %w", err)
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == 404:
		return errors.New("repositório não encontrado (confira o nome; privados não são lidos)")
	case resp.StatusCode == 403 || resp.StatusCode == 429:
		return errors.New("o GitHub limitou os pedidos; tente daqui a uma hora ou defina GITHUB_TOKEN")
	case resp.StatusCode != 200:
		return fmt.Errorf("o GitHub respondeu %d", resp.StatusCode)
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(v)
}

var extLing = map[string]string{
	".go": "Go", ".js": "JavaScript", ".mjs": "JavaScript", ".cjs": "JavaScript", ".jsx": "JavaScript", ".ts": "TypeScript", ".tsx": "TypeScript",
	".py": "Python", ".lua": "Lua", ".rs": "Rust", ".c": "C", ".h": "C", ".cc": "C++", ".cpp": "C++", ".hpp": "C++", ".java": "Java",
	".kt": "Kotlin", ".rb": "Ruby", ".php": "PHP", ".cs": "C#", ".swift": "Swift", ".css": "CSS", ".scss": "CSS", ".html": "HTML",
	".vue": "Vue", ".svelte": "Svelte", ".sql": "SQL", ".sh": "Shell", ".nep": "Nepenthes", ".dart": "Dart", ".zig": "Zig",
	".md": "Markdown", ".json": "JSON", ".yml": "YAML", ".yaml": "YAML", ".toml": "TOML",
}

var pularPasta = map[string]bool{".git": true, "node_modules": true, "vendor": true, "dist": true, "build": true, ".next": true, "target": true, "__pycache__": true, ".venv": true}

var reCopyright = regexp.MustCompile(`(?i)^\s*(?:copyright|\(c\)|©).{0,200}$`)

func (d *Digestao) baixar(ctx context.Context, r Repo, pasta string, copiar bool) error {
	u := CodeloadURL + "/" + url.PathEscape(r.Dono) + "/" + url.PathEscape(r.Nome) + "/tar.gz/" + url.PathEscape(d.Ref)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "3-Brachidium-devorar")
	resp, err := Cliente.Do(req)
	if err != nil {
		return fmt.Errorf("não consegui baixar o código: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return fmt.Errorf("download do código: o GitHub respondeu %d", resp.StatusCode)
	}
	if resp.ContentLength > maxTarball {
		return fmt.Errorf("o repositório tem %d MB compactado; o limite é %d MB", resp.ContentLength>>20, maxTarball>>20)
	}
	gz, err := gzip.NewReader(io.LimitReader(resp.Body, maxTarball+1))
	if err != nil {
		return errors.New("o download não veio no formato esperado")
	}
	tr := tar.NewReader(gz)
	ling := map[string]*Linguagem{}
	deps := map[string]bool{}
	var copiados int64
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return fmt.Errorf("download cortado: %w", err)
		}
		if h.Typeflag != tar.TypeReg {
			continue // pastas, links simbólicos e afins: ignorados
		}
		rel := h.Name
		if i := strings.IndexByte(rel, '/'); i >= 0 {
			rel = rel[i+1:] // tira a pasta "repo-sha/"
		}
		rel = path.Clean(rel)
		if rel == "." || strings.HasPrefix(rel, "../") || strings.HasPrefix(rel, "/") || pulado(rel) {
			continue
		}
		if h.Size > maxArquivo {
			continue
		}
		b, err := io.ReadAll(io.LimitReader(tr, maxArquivo+1))
		if err != nil {
			return err
		}
		if !utf8.Valid(b) || strings.IndexByte(string(b[:min(len(b), 8000)]), 0) >= 0 {
			continue // binário
		}
		base := strings.ToLower(path.Base(rel))
		dir := path.Dir(rel)
		if dir == "." && (strings.HasPrefix(base, "readme") && d.readme == "") {
			d.readme = clip(string(b), maxReadme)
		}
		if dir == "." && (strings.HasPrefix(base, "license") || strings.HasPrefix(base, "licence") || strings.HasPrefix(base, "copying")) && d.textoLicenca == "" {
			d.textoLicenca = string(b)
			for _, l := range strings.Split(string(b), "\n") {
				if reCopyright.MatchString(l) && len(d.Copyright) < 8 {
					d.Copyright = append(d.Copyright, strings.TrimSpace(l))
				}
			}
		}
		d.dependencias(base, dir, b, deps)
		if strings.Contains(rel, "_test.") || strings.Contains(rel, ".test.") || strings.Contains(rel, ".spec.") || strings.HasPrefix(rel, "test/") || strings.HasPrefix(rel, "tests/") || strings.Contains(rel, "/test/") {
			d.TemTestes = true
		}
		if l, ok := extLing[strings.ToLower(path.Ext(rel))]; ok {
			x := ling[l]
			if x == nil {
				x = &Linguagem{Nome: l}
				ling[l] = x
			}
			x.Arquivos++
			x.Linhas += strings.Count(string(b), "\n") + 1
			if l == "Lua" && len(d.arquivosLua) < 10 {
				d.arquivosLua = append(d.arquivosLua, rel)
			}
		}
		d.Arquivos++
		d.Linhas += strings.Count(string(b), "\n") + 1
		if copiar && copiados+int64(len(b)) <= maxFonte {
			destino := filepath.Join(pasta, "fonte", filepath.FromSlash(rel))
			if !strings.HasPrefix(destino, filepath.Join(pasta, "fonte")+string(filepath.Separator)) {
				continue
			}
			if err := os.MkdirAll(filepath.Dir(destino), 0o755); err != nil {
				return err
			}
			if err := os.WriteFile(destino, b, 0o644); err != nil {
				return err
			}
			copiados += int64(len(b))
		}
	}
	for _, l := range ling {
		if l.Nome != "Markdown" && l.Nome != "JSON" && l.Nome != "YAML" && l.Nome != "TOML" {
			d.Linguagens = append(d.Linguagens, *l)
		}
	}
	sort.Slice(d.Linguagens, func(i, j int) bool { return d.Linguagens[i].Linhas > d.Linguagens[j].Linhas })
	for k := range deps {
		d.Dependencias = append(d.Dependencias, k)
	}
	sort.Strings(d.Dependencias)
	if len(d.Dependencias) > 40 {
		d.Dependencias = d.Dependencias[:40]
	}
	sort.Strings(d.Entradas)
	return nil
}

func pulado(rel string) bool {
	for _, p := range strings.Split(rel, "/") {
		if pularPasta[p] {
			return true
		}
	}
	b := path.Base(rel)
	return strings.HasSuffix(b, ".min.js") || strings.HasSuffix(b, ".min.css") || strings.HasSuffix(b, ".lock") || b == "package-lock.json" || b == "go.sum"
}

var (
	reGoReq  = regexp.MustCompile(`(?m)^\s*(?:require\s+)?([a-z0-9.-]+\.[a-z]{2,}/[^\s]+)\s+v[0-9]`)
	reReqTxt = regexp.MustCompile(`(?m)^([A-Za-z0-9_.-]+)`)
)

// dependencias lê os manifestos mais comuns e marca os pontos de entrada.
func (d *Digestao) dependencias(base, dir string, b []byte, deps map[string]bool) {
	if dir != "." {
		if base == "main.go" && strings.HasPrefix(dir, "cmd/") {
			d.Entradas = append(d.Entradas, dir+"/main.go")
		}
		return
	}
	switch base {
	case "package.json":
		var p struct {
			Name    string            `json:"name"`
			Main    string            `json:"main"`
			Deps    map[string]string `json:"dependencies"`
			Scripts map[string]string `json:"scripts"`
		}
		if json.Unmarshal(b, &p) == nil {
			for k := range p.Deps {
				deps["npm: "+k] = true
			}
			if p.Main != "" {
				d.Entradas = append(d.Entradas, p.Main+" (npm "+p.Name+")")
			}
		}
	case "go.mod":
		for _, m := range reGoReq.FindAllStringSubmatch(string(b), -1) {
			deps["go: "+m[1]] = true
		}
	case "requirements.txt":
		for _, m := range reReqTxt.FindAllStringSubmatch(string(b), -1) {
			deps["python: "+m[1]] = true
		}
	case "main.go", "main.py", "index.js", "init.lua", "main.lua", "app.py", "index.html", "server.js":
		d.Entradas = append(d.Entradas, base)
	}
}

const sistemaIA = "Você é a IA do 3-Brachidium (antes chamado Nepenthes): uma plataforma brasileira em Go com linguagem própria, servidor de sites, banco, painel, IA local, API REST, WhatsApp, e que roda Lua 5.4. " +
	"Você estuda projetos do GitHub para a plataforma aprender com eles. Responda em português do Brasil, em markdown, com estas seções: " +
	"## O que o projeto faz (2 a 4 frases), ## O que aproveitar no 3-Brachidium (3 a 5 itens concretos: módulo, tag, framework, ideia de produto), " +
	"## Como absorver (passos curtos), ## Cuidados. Use só os dados recebidos; não invente recursos que o README não cita. " +
	"Se a situação da licença for 'estudo', diga que só as ideias podem ser usadas e que o código deve ser reescrito do zero, sem copiar."

func (d *Digestao) pergunta() string {
	var b strings.Builder
	fmt.Fprintf(&b, "Repositório: %s (%s)\nDescrição: %s\nEstrelas: %d\nLicença: %s → situação %s (%s)\n", d.Repo, d.Link, d.Descricao, d.Estrelas, nz(d.Licenca, "nenhuma"), d.Situacao, d.Explicacao)
	fmt.Fprintf(&b, "Arquivos de texto: %d, linhas: %d, tem testes: %v\nLinguagens:", d.Arquivos, d.Linhas, d.TemTestes)
	for i, l := range d.Linguagens {
		if i == 6 {
			break
		}
		fmt.Fprintf(&b, " %s (%d linhas);", l.Nome, l.Linhas)
	}
	if len(d.Dependencias) > 0 {
		fmt.Fprintf(&b, "\nDependências: %s", strings.Join(d.Dependencias[:min(len(d.Dependencias), 20)], ", "))
	}
	if len(d.Entradas) > 0 {
		fmt.Fprintf(&b, "\nPontos de entrada: %s", strings.Join(d.Entradas, ", "))
	}
	fmt.Fprintf(&b, "\n\nREADME (início):\n%s", clip(d.readme, 3500))
	return b.String()
}

// mapaPorRegras: o mapa sem IA, pelo que o inventário mostra.
func mapaPorRegras(d *Digestao) string {
	var b strings.Builder
	b.WriteString("## O que o projeto faz\n\n")
	if d.Descricao != "" {
		b.WriteString(d.Descricao + "\n\n")
	} else {
		b.WriteString("O repositório não tem descrição; leia o README em `fonte/` ou no link.\n\n")
	}
	b.WriteString("## O que aproveitar no 3-Brachidium\n\n")
	principal := ""
	if len(d.Linguagens) > 0 {
		principal = d.Linguagens[0].Nome
	}
	switch principal {
	case "Go":
		b.WriteString("- Está em Go, a mesma linguagem do 3-Brachidium: pode virar um módulo nativo (como `cerebro` ou `json`) ou ser chamado pelo servidor.\n")
	case "Lua":
		b.WriteString("- Está em Lua: o `nep` já roda Lua 5.4. Experimente direto: `nep fonte/" + nz(first(d.arquivosLua), "arquivo.lua") + "`.\n")
	case "JavaScript", "TypeScript", "CSS", "HTML", "Vue", "Svelte":
		b.WriteString("- É de navegador: pode entrar como componente dos sites (como entraram o ECharts e o Hilo), servido pelo próprio nep.\n")
	case "Python":
		b.WriteString("- Está em Python: o 3-Brachidium não roda Python. Aproveite a ideia e reescreva a parte útil em Go ou em Nepenthes.\n")
	case "":
		b.WriteString("- Não achei código reconhecível; talvez seja documentação ou dados.\n")
	default:
		b.WriteString("- A linguagem principal é " + principal + ": aproveite as ideias e reescreva o que servir em Go ou em Nepenthes.\n")
	}
	if d.TemTestes {
		b.WriteString("- Tem testes: eles mostram o comportamento esperado e podem ser portados junto.\n")
	}
	if len(d.Dependencias) > 0 {
		fmt.Fprintf(&b, "- Depende de %d pacote(s); confira se cada um também tem licença livre antes de absorver.\n", len(d.Dependencias))
	}
	b.WriteString("\n## Cuidados\n\n- " + d.Explicacao + ".\n")
	if d.Situacao != Livre {
		b.WriteString("- Não copie arquivos deste projeto. Use só as ideias e escreva o código do zero.\n")
	}
	return b.String()
}

func (d *Digestao) escrever(pasta string) error {
	if d.textoLicenca != "" {
		if err := os.WriteFile(filepath.Join(pasta, "LICENCA-ORIGINAL.txt"), []byte(d.textoLicenca), 0o644); err != nil {
			return err
		}
	}
	var c strings.Builder
	fmt.Fprintf(&c, "# Crédito: %s\n\n", d.Repo)
	fmt.Fprintf(&c, "Projeto original: %s\n\nLicença: %s (%s)\n\n", d.Link, nz(d.Licenca, "nenhuma"), d.Situacao)
	if len(d.Copyright) > 0 {
		c.WriteString("Avisos de copyright, que precisam ser mantidos em qualquer cópia:\n\n")
		for _, l := range d.Copyright {
			c.WriteString("    " + l + "\n")
		}
		c.WriteString("\n")
	}
	if d.Copiado {
		c.WriteString("O código em `fonte/` é do projeto original, sem mudanças. Ao usá-lo no 3-Brachidium, copie também `LICENCA-ORIGINAL.txt` e cite este crédito (como em LICENCA-LUA.txt).\n")
	} else {
		c.WriteString("O código NÃO foi copiado: a licença só permite estudar as ideias.\n")
	}
	if err := os.WriteFile(filepath.Join(pasta, "CREDITO.md"), []byte(c.String()), 0o644); err != nil {
		return err
	}
	var m strings.Builder
	fmt.Fprintf(&m, "# Digestão de %s\n\n", d.Repo)
	fmt.Fprintf(&m, "%s · %d estrelas · ref `%s` · devorado em %s\n\n", d.Link, d.Estrelas, d.Ref, d.Quando)
	fmt.Fprintf(&m, "**Licença:** %s — %s.\n\n", nz(d.Licenca, "nenhuma"), d.Explicacao)
	fmt.Fprintf(&m, "**Tamanho:** %d arquivos de texto, %d linhas%s.\n\n", d.Arquivos, d.Linhas, map[bool]string{true: ", com testes", false: ""}[d.TemTestes])
	if len(d.Linguagens) > 0 {
		m.WriteString("| Linguagem | Arquivos | Linhas |\n|---|---:|---:|\n")
		for i, l := range d.Linguagens {
			if i == 10 {
				break
			}
			fmt.Fprintf(&m, "| %s | %d | %d |\n", l.Nome, l.Arquivos, l.Linhas)
		}
		m.WriteString("\n")
	}
	if len(d.Entradas) > 0 {
		m.WriteString("**Pontos de entrada:** " + strings.Join(d.Entradas, ", ") + "\n\n")
	}
	if len(d.Dependencias) > 0 {
		m.WriteString("**Dependências:** " + strings.Join(d.Dependencias, ", ") + "\n\n")
	}
	if d.MapaPorIA {
		m.WriteString("_Mapa escrito pela IA: confira antes de seguir._\n\n")
	}
	m.WriteString(d.Mapa + "\n")
	if err := os.WriteFile(filepath.Join(pasta, "MAPA.md"), []byte(m.String()), 0o644); err != nil {
		return err
	}
	j, _ := json.MarshalIndent(d, "", "  ")
	return os.WriteFile(filepath.Join(pasta, "digestao.json"), j, 0o644)
}

func seguro(s string) string {
	return strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_' || r == '.' {
			return r
		}
		return '-'
	}, strings.Trim(s, "."))
}

func clip(s string, n int) string {
	if len(s) <= n {
		return s
	}
	s = s[:n]
	for !utf8.ValidString(s) {
		s = s[:len(s)-1]
	}
	return s + "…"
}

func nz(s, def string) string {
	if strings.TrimSpace(s) == "" {
		return def
	}
	return s
}

func first(l []string) string {
	if len(l) == 0 {
		return ""
	}
	return l[0]
}
