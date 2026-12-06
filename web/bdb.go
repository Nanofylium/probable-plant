package web

// Brachidium DB: a linguagem de consulta do banco próprio do Brachidium.
//
// O banco é o mesmo arquivo data/brach.db que os sites já usam (Store). Aqui ele
// ganha uma linguagem de consulta que aceita português e o SQL mais comum,
// índices por igualdade, agrupamentos e escrita com trava de segurança (apagar
// e atualizar sempre pedem "onde"). Nada aqui vem de outro banco: é código
// próprio, escrito para este projeto.
//
//	socios onde status = "Ativo" e valor > 20 ordenar nome limite 10
//	contar socios onde cidade = Camaçari
//	agrupar vendas por mes soma total, contar
//	SELECT nome, valor FROM socios WHERE valor >= 50 ORDER BY valor DESC LIMIT 5
//	inserir em socios {"nome": "Ana", "valor": 30}
//	atualizar socios definir status = "Inativo" onde id = 7
//	apagar de socios onde status = "Teste"
//	criar indice socios status

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/Nanofylium/probable-plant/lang"
)

// Resultado é o que toda consulta devolve (o mesmo formato que a Central usa).
type Resultado struct {
	Colunas []string `json:"colunas"`
	Linhas  [][]any  `json:"linhas"`
	Mais    bool     `json:"mais,omitempty"`   // passou do limite padrão
	Afetou  int64    `json:"afetou,omitempty"` // registros escritos
	Plano   string   `json:"plano,omitempty"`  // como a consulta foi feita
	Ms      float64  `json:"ms"`
}

// LimitePadrao é quantas linhas uma leitura sem "limite" devolve.
const LimitePadrao = 500

// Opcoes de uma consulta.
type OpcoesConsulta struct {
	Escrever bool // sem isto, só leituras são aceitas
}

// ---------- motor (cache de documentos e índices por banco) ----------

type bdbMotor struct {
	mu      sync.Mutex
	versao  string
	docs    map[int64]map[string]any
	indices map[string]map[string][]int64 // "col.campo" -> valor normalizado -> ids
	defs    []string
}

var (
	motoresMu sync.Mutex
	motores   = map[*Store]*bdbMotor{}
)

func motorDe(s *Store) *bdbMotor {
	motoresMu.Lock()
	defer motoresMu.Unlock()
	m := motores[s]
	if m == nil {
		m = &bdbMotor{}
		motores[s] = m
	}
	return m
}

type linhaDoc struct {
	id  int64
	col string
	doc map[string]any
}

// carregar devolve os documentos da coleção em ordem de id, com o cache em dia.
func (m *bdbMotor) carregar(s *Store, col string) []linhaDoc {
	s.mu.Lock()
	_ = s.reload(false)
	versao := fmt.Sprintf("%x-%x-%d", s.size, s.nextID, len(s.recs))
	recs := s.sorted(col, false)
	idxDef := s.meta["bdb:indices"]
	s.mu.Unlock()

	if versao != m.versao {
		m.versao = versao
		m.docs = map[int64]map[string]any{}
		m.indices = nil
	}
	if m.defs == nil || strings.Join(m.defs, ",") != idxDef {
		m.defs = nil
		if idxDef != "" {
			m.defs = strings.Split(idxDef, ",")
		}
		m.indices = nil
	}
	out := make([]linhaDoc, 0, len(recs))
	for _, r := range recs {
		d, ok := m.docs[r.ID]
		if !ok {
			d = docDe(r)
			m.docs[r.ID] = d
		}
		out = append(out, linhaDoc{r.ID, r.Col, d})
	}
	return out
}

func docDe(r *Record) map[string]any {
	d := map[string]any{}
	_ = json.Unmarshal([]byte(r.Data), &d)
	delete(d, "id")
	d["id"] = float64(r.ID)
	d["created_at"] = r.Created
	if r.Updated != "" {
		d["updated_at"] = r.Updated
	} else {
		d["updated_at"] = nil
	}
	return d
}

// indice devolve (montando se preciso) o índice col.campo, ou nil se não existe.
func (m *bdbMotor) indice(col, campo string, linhas []linhaDoc) map[string][]int64 {
	nome := col + "." + campo
	achou := false
	for _, d := range m.defs {
		if d == nome {
			achou = true
		}
	}
	if !achou {
		return nil
	}
	if m.indices == nil {
		m.indices = map[string]map[string][]int64{}
	}
	if ix, ok := m.indices[nome]; ok {
		return ix
	}
	ix := map[string][]int64{}
	for _, l := range linhas {
		k := bdbChave(l.doc[campo])
		ix[k] = append(ix[k], l.id)
	}
	m.indices[nome] = ix
	return ix
}

// ---------- valores ----------

func bdbNumero(v any) (float64, bool) {
	switch x := v.(type) {
	case float64:
		return x, true
	case int64:
		return float64(x), true
	case int:
		return float64(x), true
	case bool, nil:
		return 0, false
	case string:
		t := strings.TrimSpace(x)
		if t == "" || len(t) > 24 {
			return 0, false
		}
		// zeros à esquerda (CEP, telefone, CPF) continuam texto
		if len(t) > 1 && t[0] == '0' && t[1] != '.' && t[1] != ',' {
			return 0, false
		}
		if strings.Count(t, ",") == 1 && !strings.Contains(t, ".") {
			t = strings.Replace(t, ",", ".", 1)
		}
		f, err := strconv.ParseFloat(t, 64)
		if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
			return 0, false
		}
		return f, true
	}
	return 0, false
}

func bdbTexto(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	case bool:
		if x {
			return "true"
		}
		return "false"
	}
	b, _ := json.Marshal(v)
	return string(b)
}

// chave normaliza um valor para igualdade e índices: números viram número,
// texto vira minúsculo sem espaços nas pontas.
func bdbChave(v any) string {
	if v == nil {
		return "\x00nulo"
	}
	if f, ok := bdbNumero(v); ok {
		return "#" + strconv.FormatFloat(f, 'f', -1, 64)
	}
	return strings.ToLower(strings.TrimSpace(bdbTexto(v)))
}

func bdbVazio(v any) bool {
	switch x := v.(type) {
	case nil:
		return true
	case string:
		return strings.TrimSpace(x) == ""
	}
	return false
}

func bdbComparar(a, b any) int {
	fa, oka := bdbNumero(a)
	fb, okb := bdbNumero(b)
	if oka && okb {
		switch {
		case fa < fb:
			return -1
		case fa > fb:
			return 1
		}
		return 0
	}
	if a == nil && b != nil {
		return -1
	}
	if b == nil && a != nil {
		return 1
	}
	return strings.Compare(bdbSemAcento(strings.ToLower(bdbTexto(a))), bdbSemAcento(strings.ToLower(bdbTexto(b))))
}

func bdbSemAcento(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch r {
		case 'á', 'à', 'â', 'ã', 'ä':
			r = 'a'
		case 'é', 'ê', 'è', 'ë':
			r = 'e'
		case 'í', 'ì', 'î', 'ï':
			r = 'i'
		case 'ó', 'ò', 'ô', 'õ', 'ö':
			r = 'o'
		case 'ú', 'ù', 'û', 'ü':
			r = 'u'
		case 'ç':
			r = 'c'
		case 'Á', 'À', 'Â', 'Ã':
			r = 'A'
		case 'É', 'Ê':
			r = 'E'
		case 'Í':
			r = 'I'
		case 'Ó', 'Ô', 'Õ':
			r = 'O'
		case 'Ú':
			r = 'U'
		case 'Ç':
			r = 'C'
		}
		b.WriteRune(r)
	}
	return b.String()
}

// ---------- léxico ----------

type bdbTok struct {
	tipo string // p (palavra), n (número), s (texto), o (operador/símbolo), fim
	v    string
	pos  int
}

func bdbLexico(q string) ([]bdbTok, error) {
	var out []bdbTok
	rs := []rune(q)
	for i := 0; i < len(rs); {
		c := rs[i]
		switch {
		case unicode.IsSpace(c) || c == ';':
			i++
		case c == '-' && i+1 < len(rs) && rs[i+1] == '-':
			for i < len(rs) && rs[i] != '\n' {
				i++
			}
		case c == '"' || c == '\'':
			j := i + 1
			var b strings.Builder
			for ; j < len(rs); j++ {
				if rs[j] == '\\' && j+1 < len(rs) {
					j++
					b.WriteRune(rs[j])
					continue
				}
				if rs[j] == c {
					if j+1 < len(rs) && rs[j+1] == c { // '' dentro de texto SQL
						b.WriteRune(c)
						j++
						continue
					}
					break
				}
				b.WriteRune(rs[j])
			}
			if j >= len(rs) {
				return nil, fmt.Errorf("texto aberto sem fechar as aspas (posição %d)", i+1)
			}
			out = append(out, bdbTok{"s", b.String(), byteIdx(rs, i)})
			i = j + 1
		case unicode.IsDigit(c) || (c == '-' && i+1 < len(rs) && unicode.IsDigit(rs[i+1]) && podeNegativo(out)):
			j := i + 1
			for j < len(rs) && (unicode.IsDigit(rs[j]) || rs[j] == '.') {
				j++
			}
			out = append(out, bdbTok{"n", string(rs[i:j]), byteIdx(rs, i)})
			i = j
		case unicode.IsLetter(c) || c == '_':
			j := i + 1
			for j < len(rs) && (unicode.IsLetter(rs[j]) || unicode.IsDigit(rs[j]) || rs[j] == '_' || rs[j] == '-' && j+1 < len(rs) && unicode.IsLetter(rs[j+1])) {
				j++
			}
			out = append(out, bdbTok{"p", string(rs[i:j]), byteIdx(rs, i)})
			i = j
		default:
			if i+1 < len(rs) {
				two := string(rs[i : i+2])
				if two == "!=" || two == "<>" || two == "<=" || two == ">=" || two == "==" {
					out = append(out, bdbTok{"o", two, byteIdx(rs, i)})
					i += 2
					continue
				}
			}
			if strings.ContainsRune("=<>(),*{}[]:.", c) {
				out = append(out, bdbTok{"o", string(c), byteIdx(rs, i)})
				i++
				continue
			}
			return nil, fmt.Errorf("não entendi o símbolo %q (posição %d)", string(c), i+1)
		}
	}
	out = append(out, bdbTok{tipo: "fim", pos: len(q)})
	return out, nil
}

func byteIdx(rs []rune, i int) int { return len(string(rs[:i])) }

func podeNegativo(out []bdbTok) bool {
	if len(out) == 0 {
		return true
	}
	l := out[len(out)-1]
	return l.tipo == "o" && l.v != ")" || l.tipo == "p" && palavraChave(bdbNorm(l.v))
}

func bdbNorm(s string) string { return bdbSemAcento(strings.ToLower(s)) }

var bdbChaves = map[string]bool{}

func init() {
	for _, k := range strings.Fields(`onde where e and ou or nao not ordenar order por by limite limit pular offset
		agrupar group de from em into in contem contains like tem comeca termina com is nulo null vazio
		definir set valores values asc desc cresc decresc crescente decrescente having`) {
		bdbChaves[k] = true
	}
}

func palavraChave(k string) bool { return bdbChaves[k] }

// ---------- consulta ----------

type ordemItem struct {
	campo string
	desc  bool
}

type agregado struct {
	fn    string // contar soma media min max
	campo string
	nome  string
}

type consulta struct {
	tipo   string // ler contar agrupar inserir atualizar apagar colecoes indices criar-indice apagar-indice
	col    string
	campos []string
	onde   bdbExpr
	ordem  []ordemItem
	limite int
	pular  int
	grupo  string
	aggs   []agregado
	dados  map[string]any
	ordemD []string // ordem dos campos de dados
}

type bdbExpr interface {
	vale(d map[string]any) bool
}

type exE struct{ a, b bdbExpr }
type exOu struct{ a, b bdbExpr }
type exNao struct{ a bdbExpr }
type exCmp struct {
	campo string
	op    string // = != < <= > >= contem comeca termina like em nulo
	val   any
	lista []any
	re    *regexp.Regexp
}

func (x exE) vale(d map[string]any) bool   { return x.a.vale(d) && x.b.vale(d) }
func (x exOu) vale(d map[string]any) bool  { return x.a.vale(d) || x.b.vale(d) }
func (x exNao) vale(d map[string]any) bool { return !x.a.vale(d) }
func (x exCmp) vale(d map[string]any) bool {
	v, tem := d[x.campo]
	switch x.op {
	case "nulo":
		return !tem || bdbVazio(v)
	case "=":
		return tem && bdbChave(v) == bdbChave(x.val)
	case "!=":
		return !tem || bdbChave(v) != bdbChave(x.val)
	case "em":
		for _, l := range x.lista {
			if tem && bdbChave(v) == bdbChave(l) {
				return true
			}
		}
		return false
	}
	if !tem || v == nil {
		return false
	}
	switch x.op {
	case "<":
		return bdbComparar(v, x.val) < 0
	case "<=":
		return bdbComparar(v, x.val) <= 0
	case ">":
		return bdbComparar(v, x.val) > 0
	case ">=":
		return bdbComparar(v, x.val) >= 0
	case "contem":
		return strings.Contains(bdbNorm(bdbTexto(v)), bdbNorm(bdbTexto(x.val)))
	case "comeca":
		return strings.HasPrefix(bdbNorm(bdbTexto(v)), bdbNorm(bdbTexto(x.val)))
	case "termina":
		return strings.HasSuffix(bdbNorm(bdbTexto(v)), bdbNorm(bdbTexto(x.val)))
	case "like":
		return x.re.MatchString(bdbNorm(bdbTexto(v)))
	}
	return false
}

type bdbParser struct {
	q   string
	t   []bdbTok
	i   int
	sql bool
}

func (p *bdbParser) ver() bdbTok  { return p.t[p.i] }
func (p *bdbParser) prox() bdbTok { t := p.t[p.i]; p.i++; return t }
func (p *bdbParser) k() string {
	t := p.ver()
	if t.tipo != "p" {
		return ""
	}
	return bdbNorm(t.v)
}
func (p *bdbParser) k2() string {
	if p.i+1 >= len(p.t) || p.t[p.i+1].tipo != "p" {
		return ""
	}
	return bdbNorm(p.t[p.i+1].v)
}
func (p *bdbParser) sim(s string) bool {
	if t := p.ver(); t.tipo == "o" && t.v == s {
		p.i++
		return true
	}
	return false
}
func (p *bdbParser) aceita(ks ...string) bool {
	k := p.k()
	for _, x := range ks {
		if k == x {
			p.i++
			return true
		}
	}
	return false
}
func (p *bdbParser) erro(f string, a ...any) error {
	t := p.ver()
	perto := strings.TrimSpace(p.q[t.pos:])
	if len(perto) > 30 {
		perto = perto[:30] + "…"
	}
	if t.tipo == "fim" {
		perto = "fim da consulta"
	}
	return fmt.Errorf("%s (perto de: %s)", fmt.Sprintf(f, a...), perto)
}

func (p *bdbParser) nome(oque string) (string, error) {
	t := p.ver()
	if t.tipo == "p" || t.tipo == "s" {
		p.i++
		n := t.v
		for p.ver().tipo == "o" && p.ver().v == "." && p.t[p.i+1].tipo == "p" { // tabela.campo -> campo
			p.i++
			n = p.prox().v
		}
		return n, nil
	}
	return "", p.erro("esperava o nome %s", oque)
}

func (p *bdbParser) colecao() (string, error) {
	n, err := p.nome("da coleção")
	if err == nil && !ValidCol(n) {
		return "", fmt.Errorf("nome de coleção inválido: %q", n)
	}
	return n, err
}

func (p *bdbParser) valor() (any, error) {
	t := p.prox()
	switch t.tipo {
	case "s":
		return t.v, nil
	case "n":
		f, err := strconv.ParseFloat(t.v, 64)
		if err != nil {
			return nil, fmt.Errorf("número inválido: %s", t.v)
		}
		return f, nil
	case "p":
		switch bdbNorm(t.v) {
		case "true", "verdadeiro", "sim":
			return true, nil
		case "false", "falso":
			return false, nil
		case "null", "nulo":
			return nil, nil
		}
		return t.v, nil // palavra solta vale como texto: status = Ativo
	}
	p.i--
	return nil, p.erro("esperava um valor")
}

func parseConsulta(q string) (*consulta, error) {
	ts, err := bdbLexico(q)
	if err != nil {
		return nil, err
	}
	p := &bdbParser{q: q, t: ts}
	c := &consulta{tipo: "ler", limite: -1}
	k := p.k()
	switch k {
	case "":
		return nil, p.erro("comece com o nome de uma coleção ou um comando (ex.: socios onde ...)")
	case "select", "selecionar", "selecione", "mostrar", "listar", "buscar":
		p.sql = k == "select"
		p.i++
		if err := p.projecao(c); err != nil {
			return nil, err
		}
		if !p.aceita("de", "from", "em") {
			return nil, p.erro("faltou \"de\" (ou FROM) com o nome da coleção")
		}
		if c.col, err = p.colecao(); err != nil {
			return nil, err
		}
	case "de", "from":
		p.i++
		if c.col, err = p.colecao(); err != nil {
			return nil, err
		}
	case "contar", "count", "quantos", "quantas":
		p.i++
		p.aceita("de", "from", "em")
		c.tipo = "contar"
		if c.col, err = p.colecao(); err != nil {
			return nil, err
		}
	case "agrupar", "group":
		p.i++
		c.tipo = "agrupar"
		if c.col, err = p.colecao(); err != nil {
			return nil, err
		}
		if !p.aceita("por", "by") {
			return nil, p.erro("faltou \"por\": agrupar coleção por campo")
		}
		if c.grupo, err = p.nome("do campo"); err != nil {
			return nil, err
		}
		for {
			fn := normAgg(p.k())
			if fn == "" {
				break
			}
			p.i++
			a := agregado{fn: fn}
			p.sim("(")
			if fn != "contar" || p.ver().tipo == "p" && !palavraChave(p.k()) {
				if !p.sim("*") {
					if a.campo, err = p.nome("do campo"); err != nil {
						return nil, err
					}
				}
			} else {
				p.sim("*")
			}
			p.sim(")")
			c.aggs = append(c.aggs, a)
			if !p.sim(",") && !(p.k() == "e" && normAgg(p.k2()) != "") {
				break
			}
			p.aceita("e")
		}
		if len(c.aggs) == 0 {
			c.aggs = []agregado{{fn: "contar"}}
		}
	case "inserir", "insert", "adicionar", "incluir":
		p.i++
		p.aceita("em", "into", "na", "no")
		c.tipo = "inserir"
		if c.col, err = p.colecao(); err != nil {
			return nil, err
		}
		if err := p.dadosInsercao(c); err != nil {
			return nil, err
		}
	case "atualizar", "update", "alterar", "mudar":
		p.i++
		c.tipo = "atualizar"
		if c.col, err = p.colecao(); err != nil {
			return nil, err
		}
		if !p.aceita("definir", "set", "com", "para") {
			return nil, p.erro("faltou \"definir\" (ou SET) com os campos")
		}
		if err := p.atribuicoes(c); err != nil {
			return nil, err
		}
	case "apagar", "delete", "remover", "excluir":
		p.i++
		if p.aceita("indice", "index") {
			c.tipo = "apagar-indice"
			return c, p.alvoIndice(c)
		}
		p.aceita("de", "from", "em")
		c.tipo = "apagar"
		if c.col, err = p.colecao(); err != nil {
			return nil, err
		}
	case "colecoes", "tabelas", "show":
		p.i++
		p.aceita("tables", "collections", "colecoes")
		c.tipo = "colecoes"
		return c, p.fim()
	case "indices", "indexes":
		p.i++
		c.tipo = "indices"
		return c, p.fim()
	case "criar", "create":
		p.i++
		if !p.aceita("indice", "index") {
			return nil, p.erro("só sei criar índice: criar indice coleção campo")
		}
		c.tipo = "criar-indice"
		return c, p.alvoIndice(c)
	default:
		if c.col, err = p.colecao(); err != nil { // forma curta: socios onde ...
			return nil, err
		}
	}
	if err := p.clausulas(c); err != nil {
		return nil, err
	}
	if (c.tipo == "apagar" || c.tipo == "atualizar") && c.onde == nil {
		return nil, errors.New("por segurança, apagar e atualizar pedem \"onde\" (use \"onde tudo\" para valer em todos)")
	}
	return c, nil
}

func normAgg(k string) string {
	switch k {
	case "contar", "count", "total_de", "quantidade":
		return "contar"
	case "soma", "somar", "sum":
		return "soma"
	case "media", "avg", "mean":
		return "media"
	case "min", "minimo", "menor":
		return "min"
	case "max", "maximo", "maior":
		return "max"
	}
	return ""
}

func (p *bdbParser) fim() error {
	if p.ver().tipo != "fim" {
		return p.erro("sobrou texto no fim da consulta")
	}
	return nil
}

func (p *bdbParser) alvoIndice(c *consulta) error {
	p.aceita("em", "on", "de")
	var err error
	if c.col, err = p.colecao(); err != nil {
		return err
	}
	p.sim("(")
	p.sim(".")
	p.aceita("campo")
	if c.grupo, err = p.nome("do campo"); err != nil {
		return err
	}
	p.sim(")")
	return p.fim()
}

// projecao lê "nome, valor" ou "*" ou agregados (count(*), soma(valor)).
func (p *bdbParser) projecao(c *consulta) error {
	if p.sim("*") {
		return nil
	}
	for {
		if fn := normAgg(p.k()); fn != "" && p.t[p.i+1].tipo == "o" && p.t[p.i+1].v == "(" {
			p.i += 2
			a := agregado{fn: fn}
			if !p.sim("*") {
				n, err := p.nome("do campo")
				if err != nil {
					return err
				}
				a.campo = n
			}
			if !p.sim(")") {
				return p.erro("faltou fechar o parêntese")
			}
			if p.aceita("as", "como") {
				n, err := p.nome("do apelido")
				if err != nil {
					return err
				}
				a.nome = n
			}
			c.aggs = append(c.aggs, a)
		} else {
			n, err := p.nome("do campo")
			if err != nil {
				return err
			}
			c.campos = append(c.campos, n)
		}
		if !p.sim(",") {
			break
		}
	}
	if len(c.aggs) > 0 {
		c.tipo = "agrupar"
		if len(c.campos) == 0 {
			c.tipo = "agregar"
		}
	}
	return nil
}

func (p *bdbParser) dadosInsercao(c *consulta) error {
	c.dados = map[string]any{}
	if t := p.ver(); t.tipo == "o" && t.v == "{" {
		dec := json.NewDecoder(strings.NewReader(p.q[t.pos:]))
		var m map[string]any
		if err := dec.Decode(&m); err != nil {
			return fmt.Errorf("JSON inválido para inserir: %v", err)
		}
		if strings.TrimSpace(strings.Trim(p.q[t.pos+int(dec.InputOffset()):], "; \n\t")) != "" {
			return errors.New("sobrou texto depois do JSON")
		}
		c.dados = m
		c.ordemD = ordemCampos(p.q[t.pos : t.pos+int(dec.InputOffset())])
		p.i = len(p.t) - 1
		return nil
	}
	if p.sim("(") { // SQL: (a, b) VALUES (1, 'x')
		var nomes []string
		for {
			n, err := p.nome("do campo")
			if err != nil {
				return err
			}
			nomes = append(nomes, n)
			if p.sim(")") {
				break
			}
			if !p.sim(",") {
				return p.erro("esperava , ou )")
			}
		}
		if !p.aceita("values", "valores") || !p.sim("(") {
			return p.erro("faltou VALUES (...)")
		}
		for i, n := range nomes {
			if i > 0 && !p.sim(",") {
				return p.erro("faltam valores: são %d campos", len(nomes))
			}
			v, err := p.valor()
			if err != nil {
				return err
			}
			c.dados[n] = v
			c.ordemD = append(c.ordemD, n)
		}
		if !p.sim(")") {
			return p.erro("valores demais: são %d campos", len(nomes))
		}
		return p.fim()
	}
	p.aceita("com", "definir", "set")
	if err := p.atribuicoes(c); err != nil {
		return err
	}
	return p.fim()
}

func (p *bdbParser) atribuicoes(c *consulta) error {
	if c.dados == nil {
		c.dados = map[string]any{}
	}
	for {
		n, err := p.nome("do campo")
		if err != nil {
			return err
		}
		if !p.sim("=") && !p.sim(":") {
			return p.erro("esperava = depois de %s", n)
		}
		v, err := p.valor()
		if err != nil {
			return err
		}
		if _, ja := c.dados[n]; !ja {
			c.ordemD = append(c.ordemD, n)
		}
		c.dados[n] = v
		if !p.sim(",") {
			return nil
		}
	}
}

func (p *bdbParser) clausulas(c *consulta) error {
	for p.ver().tipo != "fim" {
		var err error
		switch p.k() {
		case "onde", "where", "com", "se":
			p.i++
			if p.aceita("tudo", "todos", "todas") {
				c.onde = exNao{exCmp{campo: "\x00", op: "=", val: "\x01"}} // sempre verdade
				continue
			}
			c.onde, err = p.ou()
		case "ordenar", "order", "ordem":
			p.i++
			p.aceita("por", "by")
			for {
				var it ordemItem
				if it.campo, err = p.nome("do campo"); err != nil {
					return err
				}
				switch {
				case p.aceita("desc", "decresc", "decrescente", "maior"):
					it.desc = true
				case p.aceita("asc", "cresc", "crescente", "menor"):
				}
				c.ordem = append(c.ordem, it)
				if !p.sim(",") {
					break
				}
			}
		case "limite", "limit", "primeiros", "top":
			p.i++
			c.limite, err = p.inteiro()
		case "pular", "offset", "saltar":
			p.i++
			c.pular, err = p.inteiro()
		case "group", "agrupar", "agrupado":
			p.i++
			p.aceita("por", "by")
			if len(c.aggs) == 0 {
				return p.erro("para agrupar, peça um total: contar(*), soma(campo)...")
			}
			c.tipo = "agrupar"
			c.grupo, err = p.nome("do campo")
			if err == nil && len(c.campos) > 0 {
				c.campos = nil // SELECT cidade, count(*) ... GROUP BY cidade
			}
		default:
			return p.erro("não entendi esta parte")
		}
		if err != nil {
			return err
		}
	}
	if c.tipo == "agregar" {
		c.tipo = "agrupar"
	}
	return nil
}

func (p *bdbParser) inteiro() (int, error) {
	t := p.prox()
	n, err := strconv.Atoi(t.v)
	if t.tipo != "n" || err != nil || n < 0 {
		p.i--
		return 0, p.erro("esperava um número inteiro")
	}
	return n, nil
}

func (p *bdbParser) ou() (bdbExpr, error) {
	a, err := p.e()
	if err != nil {
		return nil, err
	}
	for p.aceita("ou", "or") {
		b, err := p.e()
		if err != nil {
			return nil, err
		}
		a = exOu{a, b}
	}
	return a, nil
}

func (p *bdbParser) e() (bdbExpr, error) {
	a, err := p.nao()
	if err != nil {
		return nil, err
	}
	for p.aceita("e", "and") {
		b, err := p.nao()
		if err != nil {
			return nil, err
		}
		a = exE{a, b}
	}
	return a, nil
}

func (p *bdbParser) nao() (bdbExpr, error) {
	if p.aceita("nao", "not") {
		a, err := p.nao()
		return exNao{a}, err
	}
	if p.sim("(") {
		a, err := p.ou()
		if err != nil {
			return nil, err
		}
		if !p.sim(")") {
			return nil, p.erro("faltou fechar o parêntese")
		}
		return a, nil
	}
	return p.cmp()
}

func (p *bdbParser) cmp() (bdbExpr, error) {
	campo, err := p.nome("do campo")
	if err != nil {
		return nil, err
	}
	x := exCmp{campo: campo}
	neg := false
	// "é nulo", "is null", "is not null", "não é vazio", "está vazio"
	if k := p.k(); (k == "e" || k == "is" || k == "esta") && (p.k2() == "nulo" || p.k2() == "null" || p.k2() == "vazio" || p.k2() == "not" || p.k2() == "nao") {
		p.i++
		if p.aceita("not", "nao") {
			neg = true
		}
		if !p.aceita("nulo", "null", "vazio", "vazia") {
			return nil, p.erro("esperava nulo/vazio")
		}
		x.op = "nulo"
		if neg {
			return exNao{x}, nil
		}
		return x, nil
	}
	if p.k() == "nao" && (p.k2() == "contem" || p.k2() == "tem" || p.k2() == "em" || p.k2() == "like") || p.k() == "not" && (p.k2() == "in" || p.k2() == "like") {
		p.i++
		neg = true
	}
	t := p.ver()
	switch {
	case t.tipo == "o" && (t.v == "=" || t.v == "==" || t.v == ":"):
		x.op = "="
	case t.tipo == "o" && (t.v == "!=" || t.v == "<>"):
		x.op = "!="
	case t.tipo == "o" && (t.v == "<" || t.v == "<=" || t.v == ">" || t.v == ">="):
		x.op = t.v
	case t.tipo == "p":
		switch bdbNorm(t.v) {
		case "contem", "contains", "tem", "inclui":
			x.op = "contem"
		case "comeca":
			x.op = "comeca"
		case "termina":
			x.op = "termina"
		case "like":
			x.op = "like"
		case "em", "in":
			x.op = "em"
		case "igual":
			x.op = "="
		case "diferente":
			x.op = "!="
		case "maior", "menor":
			x.op = map[string]string{"maior": ">", "menor": "<"}[bdbNorm(t.v)]
			if p.k2() == "que" || p.k2() == "do" || p.k2() == "de" {
				p.i++
			}
			if p.k2() == "ou" && p.i+2 < len(p.t) && bdbNorm(p.t[p.i+2].v) == "igual" {
				p.i += 2
				x.op += "="
				if p.k2() == "a" {
					p.i++
				}
			}
		}
	}
	if x.op == "" {
		return nil, p.erro("esperava uma comparação depois de %s (=, >, <, contem, em...)", campo)
	}
	p.i++
	if x.op == "comeca" || x.op == "termina" {
		p.aceita("com", "por", "em")
	}
	if x.op == "=" || x.op == "!=" {
		p.aceita("a")
	}
	if x.op == "em" {
		abre := p.sim("(") || p.sim("[")
		for {
			v, err := p.valor()
			if err != nil {
				return nil, err
			}
			x.lista = append(x.lista, v)
			if !p.sim(",") {
				break
			}
		}
		if abre && !p.sim(")") && !p.sim("]") {
			return nil, p.erro("faltou fechar a lista")
		}
	} else {
		if x.val, err = p.valor(); err != nil {
			return nil, err
		}
	}
	if x.op == "like" {
		pad := regexp.QuoteMeta(bdbNorm(bdbTexto(x.val)))
		pad = strings.ReplaceAll(strings.ReplaceAll(pad, "%", ".*"), "_", ".")
		x.re = regexp.MustCompile("^" + pad + "$")
	}
	if neg {
		return exNao{x}, nil
	}
	return x, nil
}

// ---------- execução ----------

// Consultar roda uma consulta do Brachidium DB neste banco.
func (s *Store) Consultar(q string, op OpcoesConsulta) (*Resultado, error) {
	ini := time.Now()
	c, err := parseConsulta(q)
	if err != nil {
		return nil, err
	}
	escreve := c.tipo == "inserir" || c.tipo == "atualizar" || c.tipo == "apagar" || c.tipo == "criar-indice" || c.tipo == "apagar-indice"
	if escreve && !op.Escrever {
		return nil, errors.New("esta consulta muda dados e o banco foi aberto só para leitura (no brach db use --escrever; na Central, marque \"pode escrever\"; no servidor, a chave de escrita)")
	}
	m := motorDe(s)
	m.mu.Lock()
	r, err := m.rodar(s, c)
	m.mu.Unlock()
	if r != nil {
		r.Ms = math.Round(float64(time.Since(ini).Microseconds())/10) / 100
	}
	return r, err
}

func (m *bdbMotor) rodar(s *Store, c *consulta) (*Resultado, error) {
	switch c.tipo {
	case "colecoes":
		cols := s.Collections()
		nomes := make([]string, 0, len(cols))
		for n := range cols {
			nomes = append(nomes, n)
		}
		sort.Strings(nomes)
		r := &Resultado{Colunas: []string{"colecao", "registros"}}
		for _, n := range nomes {
			r.Linhas = append(r.Linhas, []any{n, cols[n]})
		}
		return r, nil
	case "indices":
		m.carregar(s, "\x00")
		r := &Resultado{Colunas: []string{"colecao", "campo"}}
		for _, d := range m.defs {
			col, campo, _ := strings.Cut(d, ".")
			r.Linhas = append(r.Linhas, []any{col, campo})
		}
		return r, nil
	case "criar-indice", "apagar-indice":
		m.carregar(s, "\x00")
		nome := c.col + "." + c.grupo
		var defs []string
		for _, d := range m.defs {
			if d != nome {
				defs = append(defs, d)
			}
		}
		if c.tipo == "criar-indice" {
			defs = append(defs, nome)
			sort.Strings(defs)
		}
		if err := s.SetMeta("bdb:indices", strings.Join(defs, ",")); err != nil {
			return nil, err
		}
		verbo := "criado"
		if c.tipo == "apagar-indice" {
			verbo = "apagado"
		}
		return &Resultado{Colunas: []string{"indice"}, Linhas: [][]any{{nome + " " + verbo}}, Afetou: 1}, nil
	case "inserir":
		t, err := tabelaDe(c.dados, c.ordemD)
		if err != nil {
			return nil, err
		}
		id, err := s.Insert(c.col, t)
		if err != nil {
			return nil, err
		}
		return &Resultado{Colunas: []string{"id"}, Linhas: [][]any{{id}}, Afetou: 1}, nil
	}

	linhas := m.carregar(s, c.col)
	sel, plano := m.filtrar(c, linhas)

	switch c.tipo {
	case "contar":
		return &Resultado{Colunas: []string{"total"}, Linhas: [][]any{{len(sel)}}, Plano: plano}, nil
	case "apagar":
		var n int64
		for _, l := range sel {
			ok, err := s.Delete(c.col, l.id)
			if err != nil {
				return &Resultado{Afetou: n}, err
			}
			if ok {
				n++
			}
		}
		return &Resultado{Colunas: []string{"apagados"}, Linhas: [][]any{{n}}, Afetou: n, Plano: plano}, nil
	case "atualizar":
		t, err := tabelaDe(c.dados, c.ordemD)
		if err != nil {
			return nil, err
		}
		var n int64
		for _, l := range sel {
			ok, err := s.Update(c.col, l.id, t)
			if err != nil {
				return &Resultado{Afetou: n}, err
			}
			if ok {
				n++
			}
		}
		return &Resultado{Colunas: []string{"atualizados"}, Linhas: [][]any{{n}}, Afetou: n, Plano: plano}, nil
	case "agrupar":
		return bdbAgrupar(c, sel, plano), nil
	}

	// leitura
	bdbOrdenar(sel, c.ordem)
	if c.ordem == nil {
		// sem ordem pedida: mais novos primeiro, como o resto do Brachidium
		for i, j := 0, len(sel)-1; i < j; i, j = i+1, j-1 {
			sel[i], sel[j] = sel[j], sel[i]
		}
	}
	if c.pular > 0 {
		if c.pular >= len(sel) {
			sel = nil
		} else {
			sel = sel[c.pular:]
		}
	}
	r := &Resultado{Plano: plano}
	lim := c.limite
	if lim < 0 {
		lim = LimitePadrao
		if len(sel) > lim {
			r.Mais = true
		}
	}
	if len(sel) > lim {
		sel = sel[:lim]
	}
	cols := c.campos
	if len(cols) == 0 {
		cols = colunasDe(s, c.col, sel)
	}
	r.Colunas = cols
	r.Linhas = make([][]any, 0, len(sel))
	for _, l := range sel {
		row := make([]any, len(cols))
		for i, k := range cols {
			row[i] = l.doc[k]
		}
		r.Linhas = append(r.Linhas, row)
	}
	return r, nil
}

// filtrar aplica o "onde", usando um índice quando há "campo = valor" indexado.
func (m *bdbMotor) filtrar(c *consulta, linhas []linhaDoc) ([]linhaDoc, string) {
	if c.onde == nil {
		return linhas, fmt.Sprintf("leu a coleção inteira (%d registros)", len(linhas))
	}
	for _, x := range igualdades(c.onde) {
		ix := m.indice(c.col, x.campo, linhas)
		if ix == nil {
			continue
		}
		ids := ix[bdbChave(x.val)]
		pos := map[int64]int{}
		for i, l := range linhas {
			pos[l.id] = i
		}
		out := make([]linhaDoc, 0, len(ids))
		for _, id := range ids {
			if i, ok := pos[id]; ok && c.onde.vale(linhas[i].doc) {
				out = append(out, linhas[i])
			}
		}
		sort.Slice(out, func(a, b int) bool { return out[a].id < out[b].id })
		return out, fmt.Sprintf("usou o índice %s.%s (%d candidatos de %d)", c.col, x.campo, len(ids), len(linhas))
	}
	out := make([]linhaDoc, 0)
	for _, l := range linhas {
		if c.onde.vale(l.doc) {
			out = append(out, l)
		}
	}
	return out, fmt.Sprintf("leu a coleção inteira (%d registros)", len(linhas))
}

// igualdades devolve os "campo = valor" ligados por "e" no topo do filtro.
func igualdades(e bdbExpr) []exCmp {
	switch x := e.(type) {
	case exCmp:
		if x.op == "=" {
			return []exCmp{x}
		}
	case exE:
		return append(igualdades(x.a), igualdades(x.b)...)
	}
	return nil
}

func bdbOrdenar(ls []linhaDoc, ordem []ordemItem) {
	if len(ordem) == 0 {
		return
	}
	sort.SliceStable(ls, func(i, j int) bool {
		for _, o := range ordem {
			c := bdbComparar(ls[i].doc[o.campo], ls[j].doc[o.campo])
			if c == 0 {
				continue
			}
			if o.desc {
				return c > 0
			}
			return c < 0
		}
		return false
	})
}

func bdbAgrupar(c *consulta, sel []linhaDoc, plano string) *Resultado {
	type acc struct {
		chave any
		n     int
		soma  []float64
		cont  []int
		min   []any
		max   []any
	}
	grupos := map[string]*acc{}
	var ordemG []string
	for _, l := range sel {
		var g any
		k := ""
		if c.grupo != "" {
			g = l.doc[c.grupo]
			k = bdbChave(g)
		}
		a := grupos[k]
		if a == nil {
			a = &acc{chave: g, soma: make([]float64, len(c.aggs)), cont: make([]int, len(c.aggs)), min: make([]any, len(c.aggs)), max: make([]any, len(c.aggs))}
			grupos[k] = a
			ordemG = append(ordemG, k)
		}
		a.n++
		for i, ag := range c.aggs {
			if ag.campo == "" {
				continue
			}
			v, ok := l.doc[ag.campo]
			if !ok || v == nil {
				continue
			}
			if f, ok := bdbNumero(v); ok {
				a.soma[i] += f
				a.cont[i]++
			}
			if a.min[i] == nil || bdbComparar(v, a.min[i]) < 0 {
				a.min[i] = v
			}
			if a.max[i] == nil || bdbComparar(v, a.max[i]) > 0 {
				a.max[i] = v
			}
		}
	}
	r := &Resultado{Plano: plano}
	if c.grupo != "" {
		r.Colunas = append(r.Colunas, c.grupo)
	}
	for _, ag := range c.aggs {
		n := ag.nome
		if n == "" {
			n = ag.fn
			if ag.campo != "" {
				n += "_" + ag.campo
			}
		}
		r.Colunas = append(r.Colunas, n)
	}
	if c.grupo == "" && len(ordemG) == 0 {
		ordemG = []string{""}
		grupos[""] = &acc{soma: make([]float64, len(c.aggs)), cont: make([]int, len(c.aggs)), min: make([]any, len(c.aggs)), max: make([]any, len(c.aggs))}
	}
	for _, k := range ordemG {
		a := grupos[k]
		var row []any
		if c.grupo != "" {
			row = append(row, a.chave)
		}
		for i, ag := range c.aggs {
			switch ag.fn {
			case "contar":
				if ag.campo == "" {
					row = append(row, a.n)
				} else {
					row = append(row, a.cont[i])
				}
			case "soma":
				row = append(row, bdbArred(a.soma[i]))
			case "media":
				if a.cont[i] == 0 {
					row = append(row, nil)
				} else {
					row = append(row, bdbArred(a.soma[i]/float64(a.cont[i])))
				}
			case "min":
				row = append(row, a.min[i])
			case "max":
				row = append(row, a.max[i])
			}
		}
		r.Linhas = append(r.Linhas, row)
	}
	// ordem: pedida pelo nome da coluna; senão, pelo valor do grupo
	idx := func(n string) int {
		for i, c := range r.Colunas {
			if strings.EqualFold(c, n) {
				return i
			}
		}
		return -1
	}
	ord := c.ordem
	if len(ord) == 0 && c.grupo != "" {
		ord = []ordemItem{{campo: c.grupo}}
	}
	sort.SliceStable(r.Linhas, func(i, j int) bool {
		for _, o := range ord {
			k := idx(o.campo)
			if k < 0 {
				continue
			}
			cmp := bdbComparar(r.Linhas[i][k], r.Linhas[j][k])
			if cmp == 0 {
				continue
			}
			return (cmp < 0) != o.desc
		}
		return false
	})
	if c.pular > 0 {
		if c.pular >= len(r.Linhas) {
			r.Linhas = nil
		} else {
			r.Linhas = r.Linhas[c.pular:]
		}
	}
	if c.limite >= 0 && len(r.Linhas) > c.limite {
		r.Linhas = r.Linhas[:c.limite]
	}
	return r
}

func bdbArred(f float64) float64 { return math.Round(f*100) / 100 }

// colunasDe: id primeiro, campos na ordem em que aparecem, datas no fim.
func colunasDe(s *Store, col string, sel []linhaDoc) []string {
	vistos := map[string]bool{"id": true, "created_at": true, "updated_at": true}
	cols := []string{"id"}
	s.mu.Lock()
	for i, l := range sel {
		if i >= 50 {
			break
		}
		if r := s.recs[l.id]; r != nil {
			for _, k := range ordemCampos(r.Data) {
				if !vistos[k] {
					vistos[k] = true
					cols = append(cols, k)
				}
			}
		}
	}
	s.mu.Unlock()
	return append(cols, "created_at", "updated_at")
}

// ordemCampos lê as bdbChaves de um objeto JSON na ordem em que estão escritas.
func ordemCampos(j string) []string {
	dec := json.NewDecoder(strings.NewReader(j))
	if t, err := dec.Token(); err != nil || t != json.Delim('{') {
		return nil
	}
	var out []string
	for dec.More() {
		t, err := dec.Token()
		if err != nil {
			return out
		}
		if k, ok := t.(string); ok {
			out = append(out, k)
		}
		var skip json.RawMessage
		if dec.Decode(&skip) != nil {
			return out
		}
	}
	return out
}

func tabelaDe(d map[string]any, ordem []string) (*lang.Table, error) {
	var b strings.Builder
	b.WriteByte('{')
	feitos := map[string]bool{}
	escreve := func(k string) error {
		if feitos[k] {
			return nil
		}
		feitos[k] = true
		if b.Len() > 1 {
			b.WriteByte(',')
		}
		kj, _ := json.Marshal(k)
		vj, err := json.Marshal(d[k])
		if err != nil {
			return err
		}
		b.Write(kj)
		b.WriteByte(':')
		b.Write(vj)
		return nil
	}
	for _, k := range ordem {
		if _, ok := d[k]; ok {
			if err := escreve(k); err != nil {
				return nil, err
			}
		}
	}
	resto := make([]string, 0)
	for k := range d {
		if !feitos[k] {
			resto = append(resto, k)
		}
	}
	sort.Strings(resto)
	for _, k := range resto {
		if err := escreve(k); err != nil {
			return nil, err
		}
	}
	b.WriteByte('}')
	v, err := lang.FromJSON(b.String())
	if err != nil {
		return nil, err
	}
	t, ok := v.(*lang.Table)
	if !ok {
		return nil, errors.New("dados inválidos")
	}
	return t, nil
}

// Copia grava uma cópia de segurança do banco (com a trava, então nenhuma
// escrita fica pela metade). A cópia é um brach.db comum: para voltar, basta pôr
// o arquivo no lugar do data/brach.db.
func (s *Store) Copia(destino string) (int64, error) {
	unlock, err := s.lock()
	if err != nil {
		return 0, err
	}
	defer unlock()
	b, err := os.ReadFile(s.file)
	if err != nil && !os.IsNotExist(err) {
		return 0, err
	}
	if err := os.MkdirAll(filepath.Dir(destino), 0o750); err != nil {
		return 0, err
	}
	tmp := destino + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return 0, err
	}
	return int64(len(b)), os.Rename(tmp, destino)
}

// Arquivo é o caminho do arquivo do banco.
func (s *Store) Arquivo() string { return s.file }
