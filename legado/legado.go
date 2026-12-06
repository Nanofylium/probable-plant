// Package legado deixa abrir, sem aviso, o que foi feito antes da troca de
// nome para Brachidium: sites, tags, atributos, bancos, pastas e programas.
// É o único lugar do código que conhece os nomes antigos.
package legado

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// Nomes antigos montados em partes, para não espalhar o nome velho pelo código.
var (
	curto  = "n" + "ep"
	longo  = "nep" + "enthes"
	Longo  = "Nep" + "enthes"
	ExtSit = "." + curto + ".html" // extensão antiga dos sites
	ExtPrg = "." + curto           // extensão antiga dos programas
	Banco  = curto + ".db"
	Trava  = curto + ".lock"
	CGI    = curto + ".cgi"
	Rota   = "/_" + curto + "/"
)

var trocas = []struct {
	re  *regexp.Regexp
	por string
}{
	{regexp.MustCompile(`(?i)<(/?)` + longo + `\b`), "<${1}brachidium"},
	{regexp.MustCompile(`<(/?)` + curto + `\b`), "<${1}brach"},
	{regexp.MustCompile(`(^|[^A-Za-z0-9_-])` + curto + `-`), "${1}brach-"},
	{regexp.MustCompile(`/_` + curto + `/`), "/_brach/"},
	{regexp.MustCompile(`\b_` + curto + `_`), "_brach_"},
	{regexp.MustCompile(`(tema|visual)="` + longo + `"`), `${1}="brachidium"`},
	{regexp.MustCompile(`\.` + curto + `\b`), ".brach"},
	{regexp.MustCompile(`\b` + curto + `\b`), "brach"},
	{regexp.MustCompile(`\b` + Longo + `\b`), "Brachidium"},
	{regexp.MustCompile(`\b` + longo + `\b`), "brachidium"},
	{regexp.MustCompile(`\b` + strings.ToUpper(longo) + `\b`), "BRACHIDIUM"},
}

// Site traduz o código de um site antigo para os nomes de agora. Um site já
// novo passa sem mudança.
func Site(src string) string {
	if !strings.Contains(src, curto) && !strings.Contains(strings.ToLower(src), longo) {
		return src
	}
	for _, t := range trocas {
		src = t.re.ReplaceAllString(src, t.por)
	}
	return src
}

// TemTag diz se o HTML tem a tag de assistente antiga.
func TemTag(src []byte) bool {
	return regexp.MustCompile(`(?i)<` + longo + `[\s>]`).Match(src)
}

// ArquivoSite devolve o site antigo da pasta (site com a extensão velha), ou "".
func ArquivoSite(pasta string) string {
	f := filepath.Join(pasta, "site"+ExtSit)
	if st, err := os.Stat(f); err == nil && !st.IsDir() {
		return f
	}
	return ""
}

// Programa: o caminho de um programa antigo quando o novo não existe.
func Programa(p string) string {
	if strings.HasSuffix(p, ".brach") {
		velho := strings.TrimSuffix(p, ".brach") + ExtPrg
		if _, err := os.Stat(p); err != nil {
			if _, err := os.Stat(velho); err == nil {
				return velho
			}
		}
	}
	return p
}

// MoverBanco renomeia o banco e a pasta de dados antigos para os nomes novos.
func MoverBanco(dir string) {
	novo := filepath.Join(dir, "brach.db")
	if _, err := os.Stat(novo); err == nil {
		return
	}
	if _, err := os.Stat(filepath.Join(dir, Banco)); err == nil {
		_ = os.Rename(filepath.Join(dir, Banco), novo)
		_ = os.Remove(filepath.Join(dir, Trava))
	}
}

// MoverPasta renomeia uma pasta antiga (em que "{}" é o nome) para a nova,
// se a nova ainda não existe. Devolve o caminho novo.
func MoverPasta(base, molde string) string {
	novo := filepath.Join(base, strings.ReplaceAll(molde, "{}", "Brachidium"))
	if _, err := os.Stat(novo); err == nil {
		return novo
	}
	for _, n := range []string{Longo, longo} {
		velho := filepath.Join(base, strings.ReplaceAll(molde, "{}", n))
		if _, err := os.Stat(velho); err == nil {
			if os.Rename(velho, novo) == nil {
				return novo
			}
			return velho
		}
	}
	return novo
}

// Rota troca o caminho antigo dos recursos internos (/_x/) pelo novo.
func TrocarRota(p string) (string, bool) {
	if strings.HasPrefix(p, Rota) || strings.Contains(p, Rota) {
		return strings.Replace(p, Rota, "/_brach/", 1), true
	}
	return p, false
}

// Nome é o nome antigo do executável, usado para achar o brach.cgi velho.
func NomeCurto() string { return curto }

// MoverPara renomeia a pasta antiga (molde com "{}") para um nome novo fixo.
func MoverPara(base, moldeVelho, novoNome string) string {
	novo := filepath.Join(base, novoNome)
	if _, err := os.Stat(novo); err == nil {
		return novo
	}
	velho := filepath.Join(base, strings.ReplaceAll(moldeVelho, "{}", Longo))
	if _, err := os.Stat(velho); err == nil && os.Rename(velho, novo) != nil {
		return velho
	}
	return novo
}

// AtualizarSite passa um site antigo da pasta para os nomes de agora: o
// arquivo ganha a extensão nova e o código, as tags novas (a mesma tradução
// que o servidor faz ao abrir). Os dados vão para brach.db.
func AtualizarSite(pasta string) {
	velho := ArquivoSite(pasta)
	novo := filepath.Join(pasta, "site.brach.html")
	if velho != "" {
		if _, err := os.Stat(novo); err != nil {
			st, _ := os.Stat(velho)
			if b, err := os.ReadFile(velho); err == nil && st != nil {
				if os.WriteFile(novo, []byte(Site(string(b))), 0o644) == nil {
					_ = os.Chtimes(novo, st.ModTime(), st.ModTime()) // a data de alteração continua a mesma
					_ = os.Remove(velho)
				}
			}
		}
	}
	idx := filepath.Join(pasta, "index.html")
	if b, err := os.ReadFile(idx); err == nil && (TemTag(b) || strings.Contains(string(b), "<"+curto)) {
		st, _ := os.Stat(idx)
		if os.WriteFile(idx, []byte(Site(string(b))), 0o644) == nil && st != nil {
			_ = os.Chtimes(idx, st.ModTime(), st.ModTime())
		}
	}
	MoverBanco(filepath.Join(pasta, "data"))
	pv := filepath.Join(pasta, "site."+curto+"-previa.html")
	if _, err := os.Stat(pv); err == nil {
		_ = os.Rename(pv, filepath.Join(pasta, "site.brach-previa.html"))
	}
}
