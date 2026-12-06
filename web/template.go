package web

// Leitura do arquivo .brach.html e tradução para código Brachidium.
//
// O HTML vira dois trechos de código Brachidium que rodam na mesma VM:
//   1. "prévio": os blocos <brach> fora de <each>/<if>, na ordem do arquivo
//      (primeiro os globais, depois os da página pedida);
//   2. "página": o HTML em si, como chamadas __w (texto fixo) e __e (valor escapado),
//      com <each> virando for e <if> virando if.
// Cada pedaço de código gerado fica na MESMA linha do arquivo original, então
// mensagens de erro apontam a linha certa do .brach.html.

import (
	"fmt"
	"github.com/Nanofylium/probable-plant/legado"
	stdhtml "html"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

type nodeKind int

const (
	kText nodeKind = iota
	kExpr
	kCode
	kPage
	kEach
	kIf
	kForm
	kLive
	kAPI
	kRoot
)

type node struct {
	kind     nodeKind
	line     int
	text     string // kText: índice em Site.texts; kExpr/kCode: código
	textIdx  int
	children []*node
	els      []*node
	inElse   bool
	// each
	v1, v2, expr string
	id           int // form, live, api, page
	attrs        []*node
	prerun       bool
	capIdx       int
	// texto editável (editavel="chave"): a tag que fecha o trecho
	edTag   string
	edDepth int
	edIdx   int
}

func (n *node) add(c *node) {
	if n.inElse {
		n.els = append(n.els, c)
	} else {
		n.children = append(n.children, c)
	}
}

// Page é uma <page route="...">.
type Page struct {
	ID    int
	Route string
	Title string
	Auth  bool
	Line  int
	// Description e Image viram as etiquetas de busca e de prévia em redes sociais.
	Description string
	Image       string
	NoIndex     bool
	// Conteudo liga a página a um tipo de <conteudo>: o item vem pelo endereço.
	Conteudo string
	re       *regexp.Regexp
	params   []string
	node     *node
}

// Form é um <form save="..."> ou <form run="...">.
type Form struct {
	ID             int
	Save           string
	Run            string
	Success        string
	Redirect       string
	Notify         string // avisar="email@..." ou "dono": manda um aviso a cada envio
	Confirm        string // confirmar="texto": responde para o e-mail digitado
	ConfirmSubject string
	Limit          int
	Line           int
	Fields         []*Field
	HasFile        bool // tem <input type="file">: o envio é multipart
	start          int
}

type Field struct {
	Name     string
	Type     string
	Label    string
	Required bool
	Multi    bool
	MaxLen   int
	Min, Max *float64
	Options  []string // nil: qualquer valor
	// campos de arquivo
	Accept string
	MaxMB  float64
	Public bool
	// textarea com data-construtor: montado no construtor visual do painel
	Builder bool
	// select com data-relacao="colecao": guarda o número de um item de outro <conteudo>
	Rel string
}

// API é um <api route="/api/x" method="GET"> com código que devolve JSON.
type API struct {
	ID     int
	Route  string
	Method string
	Line   int
	code   string
	re     *regexp.Regexp
	params []string
}

// Content é um tipo de conteúdo declarado com <conteudo nome="artigos">: o
// programador escreve os campos (como num formulário) e quem cuida do site
// cria, edita e publica os itens no painel, sem mexer no código.
type Content struct {
	Name   string
	Title  string // nome no painel ("Artigos")
	Item   string // um item ("artigo")
	Line   int
	Fields []*Field
	HTML   string // os campos, do jeito que o programador escreveu
	Order  string // campo de ordenação no painel (padrão: mais novo primeiro)
	SemAPI bool   // api="nao": fora da API automática (/api/colecao)
	Antes  string // função chamada antes de salvar (pode mudar os dados ou recusar)
	Depois string // função chamada depois de salvar
}

// Global é um <global nome="rodape">: um conjunto de campos do site inteiro
// (telefone, redes, aviso do topo…) editado numa tela só do painel.
type Global struct {
	Name, Title string
	Line        int
	Fields      []*Field
	HTML        string
}

// Editable é um trecho com editavel="chave" (ou um menu com menu-editavel="nome"): o texto padrão fica no HTML e
// quem cuida do site pode trocá-lo no painel ou direto na página.
type Editable struct {
	Key     string
	Kind    string // texto, rico (markdown), imagem, menu ou visual (construtor)
	Tag     string
	Line    int
	Default string
	start   int
}

type Live struct {
	ID    int
	Every int // segundos; 0 = só quando os dados mudam
}

type dataBlock struct {
	Name string
	JSON string
	Line int
}

// Site é um arquivo .brach.html já lido.
type Site struct {
	File   string
	Src    string
	Config map[string]string
	Data   []dataBlock
	Pages  []*Page
	Forms  []*Form
	APIs   []*API
	Lives  []*Live
	// CMS
	Contents  []*Content
	Globals   []*Global
	Editables []*Editable
	texts     []string
	root      *node
	caps      int
	cache     map[int][2]string
}

// TemplateError é um erro de estrutura no .brach.html.
type TemplateError struct {
	File string
	Line int
	Msg  string
}

func (e *TemplateError) Error() string { return fmt.Sprintf("%s:%d: %s", e.File, e.Line, e.Msg) }

var tagAlias = map[string]string{"pagina": "page", "cada": "each", "se": "if", "senao": "else", "vivo": "live", "content": "conteudo"}

var (
	edKeyRe  = regexp.MustCompile(`^[a-z0-9][a-z0-9_.-]{0,63}$`)
	edAttrRe = regexp.MustCompile(`(?i)\s(editavel|editable|menu-editavel|editable-menu|construtor|builder)\s*=\s*("[^"]*"|'[^']*'|[^\s>]+)`)
	srcAttr  = regexp.MustCompile(`(?i)\ssrc\s*=\s*("[^"]*"|'[^']*'|[^\s>]+)`)
	voidTags = map[string]bool{"img": true, "br": true, "hr": true, "input": true, "meta": true, "link": true, "source": true, "wbr": true}
	richTags = map[string]bool{"div": true, "section": true, "article": true, "aside": true, "main": true, "header": true, "footer": true, "blockquote": true, "figure": true, "details": true}
)

// Content devolve o tipo de conteúdo pelo nome.
func (s *Site) Content(name string) *Content {
	for _, c := range s.Contents {
		if c.Name == name {
			return c
		}
	}
	return nil
}

// Global devolve o bloco global pelo nome.
func (s *Site) Global(name string) *Global {
	for _, g := range s.Globals {
		if g.Name == name {
			return g
		}
	}
	return nil
}

// Editable devolve o trecho editável pela chave (a primeira declaração vale).
func (s *Site) Editable(key string) *Editable {
	for _, e := range s.Editables {
		if e.Key == key {
			return e
		}
	}
	return nil
}

// ParseSite lê o .brach.html.
// Trechos com o atributo brach-fonte (um <style brach-fonte> e um <aside brach-fonte>)
// só aparecem para quem abre o .brach.html direto no navegador ou num visualizador:
// escondem o código e mostram um aviso. O brach os tira antes de tudo, trocando
// por quebras de linha para os números de linha continuarem certos.
var fonteRe = []*regexp.Regexp{
	regexp.MustCompile(`(?is)<style\b[^>]*\bbrach-fonte\b[^>]*>.*?</style>`),
	regexp.MustCompile(`(?is)<aside\b[^>]*\bbrach-fonte\b[^>]*>.*?</aside>`),
}

func tirarFonte(src string) string {
	for _, re := range fonteRe {
		src = re.ReplaceAllStringFunc(src, func(m string) string { return strings.Repeat("\n", strings.Count(m, "\n")) })
	}
	return src
}

func ParseSite(file, src string) (*Site, error) {
	src = tirarFonte(legado.Site(src))
	s := &Site{File: file, Src: src, Config: map[string]string{}, cache: map[int][2]string{}}
	s.root = &node{kind: kRoot, line: 1}
	stack := []*node{s.root}
	var page *node
	fail := func(line int, f string, a ...any) error {
		return &TemplateError{File: file, Line: line, Msg: fmt.Sprintf(f, a...)}
	}
	lineAt := func(off int) int { return 1 + strings.Count(src[:off], "\n") }

	pos, textStart := 0, 0
	flush := func(end int) error {
		if end > textStart {
			top := stack[len(stack)-1]
			chunk := src[textStart:end]
			if strings.TrimSpace(chunk) == "" && strings.Count(chunk, "\n") > 1 {
				chunk = "\n" // linhas que só tinham <brach>, <data>… não viram linhas em branco
			}
			ns, err := s.textNodes(chunk, lineAt(textStart))
			if err != nil {
				return err
			}
			for _, n := range ns {
				top.add(n)
			}
		}
		return nil
	}
	for {
		i := strings.IndexByte(src[pos:], '<')
		if i < 0 {
			break
		}
		at := pos + i
		rest := src[at:]
		low := strings.ToLower(rest[:min(len(rest), 16)])
		ln := lineAt(at)
		switch {
		case strings.HasPrefix(low, "<!--"):
			e := strings.Index(rest, "-->")
			if e < 0 {
				return nil, fail(ln, "comentário <!-- sem -->")
			}
			// comentários HTML ficam como estão (sem {{ }}) e não escondem tags
			if err := flush(at); err != nil {
				return nil, err
			}
			stack[len(stack)-1].add(s.lit(rest[:e+3], ln))
			pos = at + e + 3
			textStart = pos
			continue
		}

		name, attrs, tagEnd, closing, ok := scanTag(rest)
		if !ok {
			pos = at + 1
			continue
		}
		lname := strings.ToLower(name)
		if a, ok := tagAlias[lname]; ok {
			lname = a
		}
		top := stack[len(stack)-1]
		end := at + tagEnd

		if closing && top.edTag != "" && lname == top.edTag {
			if top.edDepth > 0 {
				top.edDepth--
				pos = at + 1
				continue
			}
			if err := flush(at); err != nil {
				return nil, err
			}
			ed := s.Editables[top.edIdx]
			if ed.Default == "" {
				ed.Default = strings.TrimSpace(src[ed.start:at])
			}
			stack = stack[:len(stack)-1]
			pos, textStart = end, at // a tag de fechamento continua no HTML
			continue
		}
		if closing {
			switch lname {
			case "page", "each", "if", "live":
				if err := flush(at); err != nil {
					return nil, err
				}
				want := map[string]nodeKind{"page": kPage, "each": kEach, "if": kIf, "live": kLive}[lname]
				if top.kind != want {
					open := "nenhuma tag aberta"
					if top.kind != kRoot {
						open = fmt.Sprintf("<%s> aberta na linha %d", nodeName(top), top.line)
					}
					return nil, fail(ln, "fechamento </%s> não combina (%s)", lname, open)
				}
				stack = stack[:len(stack)-1]
				if lname == "page" {
					page = nil
				}
				pos, textStart = end, end
				continue
			case "form":
				if top.kind == kForm {
					if err := flush(at); err != nil {
						return nil, err
					}
					f := s.Forms[top.id]
					f.Fields = extractFields(src[f.start:at])
					for _, fd := range f.Fields {
						if fd.Type == "file" {
							f.HasFile = true
						}
					}
					stack = stack[:len(stack)-1]
					pos, textStart = end, end
					continue
				}
			}
			pos = at + 1
			continue
		}

		switch lname {
		case "brach", "api":
			closeTag := "</" + strings.ToLower(name) + ">"
			e := strings.Index(strings.ToLower(src[end:]), closeTag)
			if e < 0 {
				return nil, fail(ln, "<%s> sem %s", name, closeTag)
			}
			if err := flush(at); err != nil {
				return nil, err
			}
			code := src[end : end+e]
			if lname == "brach" {
				n := &node{kind: kCode, line: ln, text: code}
				top.add(n)
			} else {
				if top.kind != kRoot {
					return nil, fail(ln, "<api> precisa ficar fora das outras tags")
				}
				a := parseAttrs(attrs)
				route := first(a, "route", "rota")
				if route == "" {
					return nil, fail(ln, `<api> precisa de route="/api/caminho"`)
				}
				re, params := routeRegex(route)
				method := strings.ToUpper(first(a, "method", "metodo"))
				if method == "" {
					method = "GET"
				}
				s.APIs = append(s.APIs, &API{ID: len(s.APIs), Route: route, Method: method, Line: ln, code: code, re: re, params: params})
			}
			pos = end + e + len(closeTag)
			textStart = pos
			continue
		case "conteudo":
			closeTag := "</" + strings.ToLower(name) + ">"
			e := strings.Index(strings.ToLower(src[end:]), closeTag)
			if e < 0 {
				return nil, fail(ln, "<%s> sem %s", name, closeTag)
			}
			if top.kind != kRoot {
				return nil, fail(ln, "<conteudo> precisa ficar fora das outras tags")
			}
			a := parseAttrs(attrs)
			nm := first(a, "nome", "name")
			if !ValidCol(nm) || strings.HasPrefix(nm, "_") {
				return nil, fail(ln, `<conteudo> precisa de nome="colecao" (letras, números, - e _)`)
			}
			if s.Content(nm) != nil {
				return nil, fail(ln, "o tipo de conteúdo %q já foi declarado", nm)
			}
			if err := flush(at); err != nil {
				return nil, err
			}
			inner := src[end : end+e]
			c := &Content{Name: nm, Title: first(a, "titulo", "title"), Item: first(a, "item"), Line: ln, Fields: extractFields(inner), HTML: inner, Order: first(a, "ordem", "order"),
				SemAPI: strings.EqualFold(first(a, "api"), "nao") || strings.EqualFold(first(a, "api"), "não"), Antes: first(a, "antes", "before"), Depois: first(a, "depois", "after")}
			if c.Title == "" {
				c.Title = strings.ToUpper(nm[:1]) + nm[1:]
			}
			if c.Item == "" {
				c.Item = "item"
			}
			for _, f := range c.Fields {
				switch f.Name {
				case "id", "slug", "publicado", "created_at", "updated_at":
					return nil, fail(ln, "o campo %q é criado sozinho pelo Brachidium; use outro nome", f.Name)
				}
			}
			if len(c.Fields) == 0 {
				return nil, fail(ln, "<conteudo nome=%q> não tem campos (use <input name=...>, <textarea name=...>…)", nm)
			}
			if strings.Contains(inner, "{{") {
				return nil, fail(ln, "os campos de <conteudo> são HTML fixo: {{ }} não vale aqui")
			}
			s.Contents = append(s.Contents, c)
			pos = end + e + len(closeTag)
			textStart = pos
			continue
		case "global":
			e := strings.Index(strings.ToLower(src[end:]), "</global>")
			if e < 0 {
				return nil, fail(ln, "<global> sem </global>")
			}
			if top.kind != kRoot {
				return nil, fail(ln, "<global> precisa ficar fora das outras tags")
			}
			a := parseAttrs(attrs)
			nm := first(a, "nome", "name")
			if !ValidCol(nm) {
				return nil, fail(ln, `<global> precisa de nome="chave" (letras, números, - e _)`)
			}
			if s.Global(nm) != nil {
				return nil, fail(ln, "o global %q já foi declarado", nm)
			}
			if err := flush(at); err != nil {
				return nil, err
			}
			inner := src[end : end+e]
			if strings.Contains(inner, "{{") {
				return nil, fail(ln, "os campos de <global> são HTML fixo: {{ }} não vale aqui")
			}
			g := &Global{Name: nm, Title: first(a, "titulo", "title"), Line: ln, Fields: extractFields(inner), HTML: inner}
			if g.Title == "" {
				g.Title = strings.ToUpper(nm[:1]) + nm[1:]
			}
			if len(g.Fields) == 0 {
				return nil, fail(ln, "<global nome=%q> não tem campos", nm)
			}
			s.Globals = append(s.Globals, g)
			pos = end + e + len("</global>")
			textStart = pos
			continue
		case "data":
			e := strings.Index(strings.ToLower(src[end:]), "</data>")
			if e < 0 {
				return nil, fail(ln, "<data> sem </data>")
			}
			a := parseAttrs(attrs)
			nm := first(a, "name", "nome")
			if !isIdent(nm) {
				return nil, fail(ln, `<data> precisa de name="nome_valido"`)
			}
			if err := flush(at); err != nil {
				return nil, err
			}
			s.Data = append(s.Data, dataBlock{Name: nm, JSON: src[end : end+e], Line: lineAt(end)})
			pos = end + e + len("</data>")
			textStart = pos
			continue
		case "brach-config":
			if err := flush(at); err != nil {
				return nil, err
			}
			for k, v := range parseAttrs(attrs) {
				s.Config[k] = v
			}
			pos, textStart = end, end
			continue
		case "page", "each", "if", "live":
			if err := flush(at); err != nil {
				return nil, err
			}
			n := &node{line: ln}
			a := parseAttrs(attrs)
			switch lname {
			case "page":
				if page != nil {
					return nil, fail(ln, "uma <page> não pode ficar dentro de outra")
				}
				if top.kind != kRoot {
					return nil, fail(ln, "<page> não pode ficar dentro de <%s>", kindName(top.kind))
				}
				route := first(a, "route", "rota")
				if route == "" {
					return nil, fail(ln, `<page> precisa do atributo route="/caminho"`)
				}
				n.kind = kPage
				n.id = len(s.Pages)
				re, params := routeRegex(route)
				_, auth := a["auth"]
				_, restr := a["restrita"]
				_, noindex := a["noindex"]
				s.Pages = append(s.Pages, &Page{ID: n.id, Route: route, Title: first(a, "title", "titulo"), Auth: auth || restr, Line: ln, re: re, params: params, node: n,
					Description: first(a, "description", "descricao"), Image: first(a, "image", "imagem"), NoIndex: noindex, Conteudo: first(a, "conteudo", "content")})
				if c := s.Pages[n.id].Conteudo; c != "" && len(params) == 0 {
					return nil, fail(ln, `<page conteudo="%s"> precisa de um endereço com parte variável, como route="/%s/:slug"`, c, c)
				}
				page = n
			case "each":
				m := eachRe.FindStringSubmatch(attrs)
				if m == nil {
					return nil, fail(ln, `use <each item in="lista"> (ou <cada item em="lista">)`)
				}
				n.kind, n.v1, n.v2 = kEach, m[1], m[2]
				n.expr = m[4] + m[5]
			case "if":
				cond, ok := a["test"]
				if !ok {
					cond, ok = a["teste"]
				}
				if !ok || strings.TrimSpace(cond) == "" {
					return nil, fail(ln, `use <if test="condição"> (ou <se teste="condição">)`)
				}
				n.kind, n.expr = kIf, cond
			case "live":
				n.kind = kLive
				n.id = len(s.Lives)
				every, _ := strconv.Atoi(first(a, "every", "cada"))
				if every < 0 {
					every = 0
				}
				if every > 0 && every < 2 {
					every = 2
				}
				s.Lives = append(s.Lives, &Live{ID: n.id, Every: every})
			}
			top.add(n)
			stack = append(stack, n)
			pos, textStart = end, end
			continue
		case "else":
			if err := flush(at); err != nil {
				return nil, err
			}
			if (top.kind != kIf && top.kind != kEach) || top.inElse {
				return nil, fail(ln, "<else> só pode aparecer dentro de <if> ou <each>")
			}
			top.inElse = true
			pos, textStart = end, end
			continue
		case "form":
			a := parseAttrs(attrs)
			save, run := first(a, "save", "salvar"), first(a, "run", "executar")
			if save == "" && run == "" {
				pos = at + 1
				continue
			}
			if save != "" && !ValidCol(save) {
				return nil, fail(ln, "nome de coleção inválido em save=%q (use letras, números, - e _)", save)
			}
			if run != "" && !isIdent(run) {
				return nil, fail(ln, "run=%q precisa ser o nome de uma função", run)
			}
			if err := flush(at); err != nil {
				return nil, err
			}
			limit := 5
			if l, err := strconv.Atoi(first(a, "limit", "limite")); err == nil && l > 0 {
				limit = l
			}
			success := first(a, "success", "sucesso")
			if _, has := a["success"]; !has && success == "" {
				if _, has2 := a["sucesso"]; !has2 {
					success = "Recebido! Obrigado pelo contato."
				}
			}
			f := &Form{ID: len(s.Forms), Save: save, Run: run, Success: success, Redirect: first(a, "redirect", "redirecionar"),
				Notify: first(a, "notify", "avisar"), Confirm: first(a, "confirmar", "confirm"), ConfirmSubject: first(a, "confirmar-assunto", "confirm-subject"),
				Limit: limit, Line: ln, start: end}
			if f.Notify == "" {
				if _, has := a["avisar"]; has {
					f.Notify = "dono"
				} else if _, has := a["notify"]; has {
					f.Notify = "dono"
				}
			}
			if f.Notify != "" && f.Notify != "dono" && f.Notify != "owner" && f.Notify != "painel" {
				for _, x := range splitAddrs(f.Notify) {
					if _, err := cleanAddr(x); err != nil {
						return nil, fail(ln, "avisar=%q: %q não é um e-mail válido (use avisar=\"dono\" para o endereço do painel)", f.Notify, x)
					}
				}
			}
			s.Forms = append(s.Forms, f)
			n := &node{kind: kForm, line: ln, id: f.ID}
			clean := formAttrStrip.ReplaceAllString(" "+attrs, "")
			clean = strings.TrimRight(clean, " /")
			ns, err := s.textNodes(clean, ln)
			if err != nil {
				return nil, err
			}
			n.attrs = ns
			top.add(n)
			stack = append(stack, n)
			pos, textStart = end, end
			continue
		}
		if top.edTag != "" && lname == top.edTag {
			top.edDepth++ // mesma tag aninhada dentro do trecho editável
		}
		if m := edAttrRe.FindStringSubmatch(attrs); m != nil {
			key := strings.Trim(m[2], `"'`)
			if !edKeyRe.MatchString(key) {
				return nil, fail(ln, `editavel=%q: use letras minúsculas, números, ponto, - ou _ (ex.: editavel="capa.titulo")`, key)
			}
			if top.edTag != "" {
				return nil, fail(ln, "um trecho editável não pode ficar dentro de outro (linha %d)", top.line)
			}
			if err := flush(at); err != nil {
				return nil, err
			}
			kind := "texto"
			switch {
			case strings.EqualFold(m[1], "construtor") || strings.EqualFold(m[1], "builder"):
				if voidTags[lname] {
					return nil, fail(ln, "construtor precisa de uma tag com conteúdo, como <section>")
				}
				kind = "visual"
			case strings.Contains(strings.ToLower(m[1]), "menu"):
				if voidTags[lname] {
					return nil, fail(ln, "menu-editavel precisa de uma tag com conteúdo, como <nav>")
				}
				kind = "menu"
			case lname == "img":
				kind = "imagem"
			case voidTags[lname]:
				return nil, fail(ln, "editavel não funciona em <%s>", lname)
			case richTags[lname]:
				kind = "rico"
			}
			if old := s.Editable(key); old != nil && old.Kind != kind {
				return nil, fail(ln, "editavel=%q já foi usado na linha %d com outro tipo de tag", key, old.Line)
			}
			q := strconv.Quote(key)
			open := strings.Replace(rest[:tagEnd], m[0], ` data-brach-ed=`+q+` data-brach-tipo="`+kind+`"`, 1)
			ed := &Editable{Key: key, Kind: kind, Tag: lname, Line: ln, start: end}
			idx := len(s.Editables)
			s.Editables = append(s.Editables, ed)
			if kind == "imagem" {
				sm := srcAttr.FindStringSubmatch(open)
				if sm == nil {
					return nil, fail(ln, `<img editavel=%q> precisa de src="imagem-padrão"`, key)
				}
				ed.Default = strings.Trim(sm[1], `"'`)
				open = strings.Replace(open, sm[0], ` src="{{ __edsrc(`+q+`) }}"`, 1)
			}
			ns, err := s.textNodes(open, ln)
			if err != nil {
				return nil, err
			}
			for _, c := range ns {
				top.add(c)
			}
			pos, textStart = end, end
			if kind == "imagem" {
				continue
			}
			n := &node{kind: kIf, line: ln, expr: "__edhas(" + q + ")", edTag: lname, edIdx: idx}
			n.children = []*node{{kind: kExpr, line: ln, text: "__ed(" + q + ")"}}
			n.inElse = true
			top.add(n)
			stack = append(stack, n)
			continue
		}
		pos = at + 1
	}
	if err := flush(len(src)); err != nil {
		return nil, err
	}
	if len(stack) > 1 {
		t := stack[len(stack)-1]
		return nil, fail(t.line, "a tag <%s> aberta na linha %d não foi fechada", nodeName(t), t.line)
	}
	for _, p := range s.Pages {
		if p.Conteudo != "" && s.Content(p.Conteudo) == nil {
			return nil, fail(p.Line, `<page conteudo="%s">: não existe <conteudo nome="%s"> neste arquivo`, p.Conteudo, p.Conteudo)
		}
	}
	s.markPrerun(s.root)
	return s, nil
}

var (
	eachRe        = regexp.MustCompile(`^\s*([\pL_][\pL\pN_]*)(?:\s*,\s*([\pL_][\pL\pN_]*))?\s+(?:in|em)\s*=\s*("([^"]*)"|'([^']*)')\s*/?\s*$`)
	formAttrStrip = regexp.MustCompile(`(?i)\s(save|salvar|run|executar|success|sucesso|redirect|redirecionar|notify|avisar|confirmar-assunto|confirm-subject|confirmar|confirm|limit|limite|method|action)(\s*=\s*("[^"]*"|'[^']*'|[^\s>]+))?`)
	identRe       = regexp.MustCompile(`^[\pL_][\pL\pN_]*$`)
)

func isIdent(s string) bool { return identRe.MatchString(s) }

func nodeName(n *node) string {
	if n.edTag != "" {
		return n.edTag + " editavel"
	}
	return kindName(n.kind)
}

func kindName(k nodeKind) string {
	return map[nodeKind]string{kPage: "page", kEach: "each", kIf: "if", kForm: "form", kLive: "live"}[k]
}

func first(a map[string]string, keys ...string) string {
	for _, k := range keys {
		if v, ok := a[k]; ok {
			return v
		}
	}
	return ""
}

// scanTag lê "<nome atributos>" ou "</nome>" respeitando aspas.
func scanTag(s string) (name, attrs string, end int, closing, ok bool) {
	i := 1
	if i < len(s) && s[i] == '/' {
		closing = true
		i++
	}
	st := i
	for i < len(s) && (s[i] == '-' || s[i] == '_' || unicode.IsLetter(rune(s[i])) || (i > st && s[i] >= '0' && s[i] <= '9')) {
		i++
	}
	if i == st {
		return
	}
	name = s[st:i]
	if i < len(s) && !(s[i] == '>' || s[i] == '/' || s[i] == ' ' || s[i] == '\t' || s[i] == '\n' || s[i] == '\r') {
		return
	}
	as := i
	var q byte
	for ; i < len(s); i++ {
		c := s[i]
		if q != 0 {
			if c == q {
				q = 0
			}
			continue
		}
		if c == '"' || c == '\'' {
			q = c
			continue
		}
		if c == '>' {
			return name, s[as:i], i + 1, closing, true
		}
	}
	return
}

var attrRe = regexp.MustCompile(`([^\s=/>"']+)(?:\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s>"']+)))?`)

func parseAttrs(s string) map[string]string {
	r := map[string]string{}
	for _, m := range attrRe.FindAllStringSubmatch(s, -1) {
		r[strings.ToLower(m[1])] = m[2] + m[3] + m[4]
	}
	return r
}

func routeRegex(route string) (*regexp.Regexp, []string) {
	if route == "404" {
		return nil, nil
	}
	r := "/" + strings.Trim(route, "/")
	var names []string
	var b strings.Builder
	b.WriteString("^")
	for _, seg := range strings.Split(r, "/")[1:] {
		b.WriteString("/")
		switch {
		case strings.HasPrefix(seg, ":") && isIdent(seg[1:]):
			names = append(names, seg[1:])
			b.WriteString("([^/]+)")
		case seg == "*":
			names = append(names, "resto")
			b.WriteString("(.*)")
		default:
			b.WriteString(regexp.QuoteMeta(seg))
		}
	}
	if r == "/" {
		return regexp.MustCompile(`^/$`), nil
	}
	b.WriteString("$")
	return regexp.MustCompile(b.String()), names
}

func (s *Site) lit(text string, line int) *node {
	s.texts = append(s.texts, text)
	return &node{kind: kText, line: line, textIdx: len(s.texts) - 1}
}

// textNodes divide um trecho de HTML em texto fixo e {{ expressões }}.
func (s *Site) textNodes(t string, line int) ([]*node, error) {
	var out []*node
	for {
		i := strings.Index(t, "{{")
		if i < 0 {
			break
		}
		j := strings.Index(t[i+2:], "}}")
		if j < 0 {
			return nil, &TemplateError{File: s.File, Line: line + strings.Count(t[:i], "\n"), Msg: "{{ sem }}"}
		}
		if i > 0 {
			out = append(out, s.lit(t[:i], line))
			line += strings.Count(t[:i], "\n")
		}
		expr := t[i+2 : i+2+j]
		if strings.TrimSpace(expr) == "" {
			return nil, &TemplateError{File: s.File, Line: line, Msg: "{{ }} vazio"}
		}
		out = append(out, &node{kind: kExpr, line: line, text: expr})
		line += strings.Count(expr, "\n")
		t = t[i+2+j+2:]
	}
	if t != "" {
		out = append(out, s.lit(t, line))
	}
	return out, nil
}

// markPrerun marca os <brach> que rodam antes do HTML (fora de each/if/live).
func (s *Site) markPrerun(n *node) {
	for _, c := range n.children {
		switch c.kind {
		case kCode:
			c.prerun = true
			c.capIdx = s.caps
			s.caps++
		case kPage, kForm:
			s.markPrerun(c)
		}
	}
}

// ---------- geração de código ----------

type gen struct {
	b    strings.Builder
	line int
	tmp  int
}

func (g *gen) at(line int) {
	if g.line < line {
		g.b.WriteString(strings.Repeat("\n", line-g.line))
		g.line = line
	} else {
		g.b.WriteByte(' ')
	}
}

func (g *gen) put(s string) {
	g.b.WriteString(s)
	g.line += strings.Count(s, "\n")
}

// code escreve um bloco de código do usuário e termina a linha (um # no fim não engole o que vem depois).
func (g *gen) code(line int, src string) {
	g.at(line)
	g.put(src)
	g.put("\n")
}

// Sources devolve o código prévio e o código da página para a página pedida
// (page < 0: nenhuma, usado pelas APIs).
func (s *Site) Sources(page int) (pre, body string) {
	if c, ok := s.cache[page]; ok {
		return c[0], c[1]
	}
	var p, r gen
	p.line, r.line = 1, 1
	var walkPre func(n *node)
	walkPre = func(n *node) {
		for _, c := range n.children {
			switch c.kind {
			case kCode:
				if c.prerun {
					p.at(c.line)
					p.put(fmt.Sprintf("__cap(%d) ", c.capIdx))
					p.put(c.text)
					p.put(fmt.Sprintf("\n__endcap(%d)", c.capIdx))
				}
			case kPage:
				if c.id == page {
					walkPre(c)
				}
			case kForm:
				walkPre(c)
			}
		}
	}
	walkPre(s.root)
	s.walk(&r, s.root.children, page)
	pre, body = p.b.String(), r.b.String()
	s.cache[page] = [2]string{pre, body}
	return
}

func (s *Site) walk(g *gen, nodes []*node, page int) {
	for _, n := range nodes {
		switch n.kind {
		case kText:
			g.at(n.line)
			g.put(fmt.Sprintf("__w(%d)", n.textIdx))
		case kExpr:
			g.at(n.line)
			g.put("__e(" + n.text + ")")
		case kCode:
			if n.prerun {
				g.at(n.line)
				g.put(fmt.Sprintf("__wcap(%d)", n.capIdx))
			} else {
				g.code(n.line, n.text)
			}
		case kPage:
			if n.id == page {
				s.walk(g, n.children, page)
			}
		case kIf:
			g.at(n.line)
			g.put("if (" + n.expr + ") do")
			s.walk(g, n.children, page)
			if len(n.els) > 0 {
				g.put(" else")
				s.walk(g, n.els, page)
			}
			g.put(" end")
		case kEach:
			g.tmp++
			c, i := fmt.Sprintf("__c%d", g.tmp), fmt.Sprintf("__i%d", g.tmp)
			g.at(n.line)
			if n.v2 == "" {
				g.put(fmt.Sprintf("if true do let %s = __vals(%s) for %s, %s in %s do let loop = __loop(%s, %s)", c, n.expr, i, n.v1, c, i, c))
			} else {
				pv := fmt.Sprintf("__p%d", g.tmp)
				g.put(fmt.Sprintf("if true do let %s = __pairs(%s) for %s, %s in %s do let %s = %s[0] let %s = %s[1] let loop = __loop(%s, %s)",
					c, n.expr, i, pv, c, n.v1, pv, n.v2, pv, i, c))
			}
			s.walk(g, n.children, page)
			g.put(" end")
			if len(n.els) > 0 { // <else> no <each>: quando a lista está vazia
				g.put(fmt.Sprintf(" if len(%s) == 0 do", c))
				s.walk(g, n.els, page)
				g.put(" end")
			}
			g.put(" end")
		case kForm:
			g.at(n.line)
			g.put(fmt.Sprintf("__fo(%d)", n.id))
			s.walk(g, n.attrs, page)
			g.put(" __fa()")
			s.walk(g, n.children, page)
			g.put(" __fe()")
		case kLive:
			g.at(n.line)
			g.put(fmt.Sprintf("__lo(%d)", n.id))
			s.walk(g, n.children, page)
			g.put(fmt.Sprintf(" __lc(%d)", n.id))
		}
	}
}

// APISource gera o código de uma <api>: uma função cujo valor de retorno vira JSON.
func (s *Site) APISource(a *API) string {
	var g gen
	g.line = 1
	g.at(a.Line)
	g.put("fn __api() do ")
	g.put(a.code)
	g.put("\nend")
	return g.b.String()
}

// ---------- campos de formulário ----------

var (
	fieldRe  = regexp.MustCompile(`(?is)<(input|select|textarea)\b((?:[^>"']|"[^"]*"|'[^']*')*)>`)
	selectRe = regexp.MustCompile(`(?is)<select\b(?:[^>"']|"[^"]*"|'[^']*')*>(.*?)</select>`)
	optionRe = regexp.MustCompile(`(?is)<option\b((?:[^>"']|"[^"]*"|'[^']*')*)>`)
	tagsRe   = regexp.MustCompile(`(?s)<[^>]*>`)
	spaceRe  = regexp.MustCompile(`\s+`)
	keyRe    = regexp.MustCompile(`^[\pL\pN_\-]{1,64}$`)
)

func stripTags(s string) string {
	return strings.TrimSpace(spaceRe.ReplaceAllString(tagsRe.ReplaceAllString(s, " "), " "))
}

// labelFor acha o texto do <label> que envolve o campo, para mensagens de erro legíveis.
func labelFor(html string, off, length int) string {
	before := strings.ToLower(html[:off])
	l := strings.LastIndex(before, "<label")
	if l < 0 || strings.Contains(before[l:], "</label>") {
		return ""
	}
	gt := strings.IndexByte(html[l:off], '>')
	if gt < 0 {
		return ""
	}
	txt := stripTags(html[l+gt+1 : off])
	if txt == "" {
		after := html[off+length:]
		if e := strings.Index(strings.ToLower(after), "</label>"); e >= 0 {
			txt = stripTags(after[:e])
		}
	}
	if txt == "" || strings.Contains(txt, "{{") {
		return ""
	}
	if utf8.RuneCountInString(txt) > 40 {
		txt = strings.TrimSpace(string([]rune(txt)[:40])) + "…"
	}
	return txt
}

func extractFields(html string) []*Field {
	var list []*Field
	byName := map[string]*Field{}
	for _, m := range fieldRe.FindAllStringSubmatchIndex(html, -1) {
		full := html[m[0]:m[1]]
		tag := strings.ToLower(html[m[2]:m[3]])
		at := parseAttrs(html[m[4]:m[5]])
		name := at["name"]
		typ := strings.ToLower(at["type"])
		if typ == "" {
			typ = tag
			if tag == "input" {
				typ = "text"
			}
		}
		if name == "" || strings.HasPrefix(name, "_brach") {
			continue
		}
		switch typ {
		case "submit", "button", "reset", "image":
			continue
		}
		multi := strings.HasSuffix(name, "[]") && typ != "file"
		key := strings.TrimSuffix(name, "[]")
		if !keyRe.MatchString(key) {
			continue
		}
		f := byName[key]
		if f == nil {
			label := at["data-label"]
			if label == "" {
				label = at["title"]
			}
			if label == "" {
				label = labelFor(html, m[0], len(full))
			}
			if label == "" {
				label = strings.NewReplacer("_", " ", "-", " ").Replace(key)
				r := []rune(label)
				r[0] = unicode.ToUpper(r[0])
				label = string(r)
			}
			f = &Field{Name: key, Type: typ, Label: label, Multi: multi}
			byName[key] = f
			list = append(list, f)
		}
		if _, ok := at["required"]; ok {
			f.Required = true
		}
		if typ == "file" {
			f.Accept = strings.ToLower(at["accept"])
			f.MaxMB = 5
			if v, err := strconv.ParseFloat(first(at, "data-max-mb", "data-max"), 64); err == nil && v > 0 {
				f.MaxMB = min(v, 20)
			}
			_, pub := at["data-publico"]
			_, pub2 := at["data-public"]
			f.Public = pub || pub2
		}
		if v, err := strconv.Atoi(at["maxlength"]); err == nil {
			f.MaxLen = v
		}
		if r := first(at, "data-relacao", "data-relation"); r != "" && tag == "select" {
			f.Rel = r
		}
		if typ == "textarea" {
			_, b1 := at["data-construtor"]
			_, b2 := at["data-builder"]
			f.Builder = b1 || b2
		}
		if v, err := strconv.ParseFloat(at["min"], 64); err == nil {
			f.Min = &v
		}
		if v, err := strconv.ParseFloat(at["max"], 64); err == nil {
			f.Max = &v
		}
		dynamic := []string{"dyn"}
		if typ == "radio" || typ == "checkbox" {
			val, has := at["value"]
			if !has {
				val = "on"
			}
			if strings.Contains(val, "{{") {
				f.Options = dynamic
			} else if !(len(f.Options) == 1 && f.Options[0] == "dyn") {
				f.Options = append(f.Options, val)
			}
		}
		if tag == "select" {
			sm := selectRe.FindStringSubmatch(html[m[0]:])
			if sm != nil {
				body := sm[1]
				lb := strings.ToLower(body)
				if strings.Contains(body, "{{") || strings.Contains(lb, "<each") || strings.Contains(lb, "<cada") {
					f.Options = dynamic
				} else {
					var opts []string
					idx := optionRe.FindAllStringSubmatchIndex(body, -1)
					for k, o := range idx {
						oa := parseAttrs(body[o[2]:o[3]])
						if v, ok := oa["value"]; ok {
							opts = append(opts, stdhtml.UnescapeString(v))
							continue
						}
						end := len(body)
						if k+1 < len(idx) {
							end = idx[k+1][0]
						}
						opts = append(opts, stdhtml.UnescapeString(stripTags(body[o[1]:end])))
					}
					f.Options = opts
				}
			}
		}
	}
	for _, f := range list {
		if f.Rel != "" {
			f.Options = nil // relação: o servidor confere se o item existe
		} else if len(f.Options) == 1 && f.Options[0] == "dyn" {
			f.Options = nil // opções geradas pelo código: aceita qualquer valor
		} else if f.Options != nil {
			sort.Strings(f.Options)
		}
	}
	return list
}

func hasOption(opts []string, v string) bool {
	i := sort.SearchStrings(opts, v)
	return i < len(opts) && opts[i] == v
}

// formOn diz se o formulário aparece na página (no layout ou dentro dela).
func (s *Site) formOn(page, form int) bool {
	var walk func(ns []*node) bool
	walk = func(ns []*node) bool {
		for _, n := range ns {
			switch n.kind {
			case kForm:
				if n.id == form || walk(n.children) {
					return true
				}
			case kPage:
				if n.id == page && walk(n.children) {
					return true
				}
			case kIf, kEach:
				if walk(n.children) || walk(n.els) {
					return true
				}
			case kLive:
				if walk(n.children) {
					return true
				}
			}
		}
		return false
	}
	return walk(s.root.children)
}

// hasRoute diz se o site escreveu uma rota fixa para path (como /feed.xml).
// Rotas com partes variáveis (/:slug, /*) não contam: senão uma página
// "/:slug" engoliria o feed, o sitemap e o robots.txt automáticos.
func (s *Site) hasRoute(path string) bool {
	fixed := func(route string) bool { return !strings.ContainsAny(route, ":*") }
	for _, p := range s.Pages {
		if p.re != nil && fixed(p.Route) && p.re.MatchString(path) {
			return true
		}
	}
	for _, a := range s.APIs {
		if fixed(a.Route) && a.re.MatchString(path) {
			return true
		}
	}
	return false
}
