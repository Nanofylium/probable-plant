package web

import (
	"bytes"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/Nanofylium/probable-plant/lang"
	"github.com/go-pdf/fpdf"
	"rsc.io/qr"
)

// pdf({...}) — devolve um PDF em vez da página (contrato, carteirinha,
// relatório, comprovante), com a biblioteca go-pdf/fpdf (MIT):
//
//	pdf({titulo: "Contrato", subtitulo: "...", texto: "## Cláusula 1\nParágrafo...\n- item",
//	     tabela: [["Mês", "Valor"], ["Janeiro", "R$ 30,00"]], qr: "https://...",
//	     rodape: "...", arquivo: "contrato.pdf", baixar: false})
//
// O texto aceita parágrafos, "## títulos", "- listas" e **negrito** inteiro
// numa linha. As fontes embutidas cobrem português (acentos, ç, €, –);
// caracteres chineses ainda não (precisam de uma fonte TrueType CJK).

var reNomePDF = regexp.MustCompile(`[^A-Za-z0-9._-]+`)

func (s *Server) pdfBuiltins(def func(string, func([]lang.Value) (lang.Value, error))) {
	def("pdf", func(a []lang.Value) (lang.Value, error) {
		t, ok := argv(a, 0).(*lang.Table)
		if !ok {
			return nil, fmt.Errorf("pdf: passe uma tabela, ex.: pdf({titulo: \"Relatório\", texto: \"...\"})")
		}
		b, err := montarPDF(t)
		if err != nil {
			return nil, err
		}
		nome := reNomePDF.ReplaceAllString(optStr(t, "arquivo", "documento.pdf"), "-")
		if !strings.HasSuffix(strings.ToLower(nome), ".pdf") {
			nome += ".pdf"
		}
		disp := "inline"
		if v, _ := t.Get("baixar"); v == true {
			disp = "attachment"
		}
		return nil, stop(halt{kind: "arquivo", body: b, mime: "application/pdf", to: disp + `; filename="` + nome + `"`})
	})
}

func montarPDF(t *lang.Table) ([]byte, error) {
	p := fpdf.New("P", "mm", "A4", "")
	tr := p.UnicodeTranslatorFromDescriptor("") // UTF-8 -> cp1252 (português)
	p.SetTitle(optStr(t, "titulo", "Documento"), true)
	p.SetCreator("3-Brachidium", true)
	p.SetMargins(20, 20, 20)
	p.SetAutoPageBreak(true, 22)
	rodape := optStr(t, "rodape", "")
	p.SetFooterFunc(func() {
		p.SetY(-15)
		p.SetFont("Helvetica", "", 8)
		p.SetTextColor(120, 120, 120)
		txt := fmt.Sprintf("Página %d", p.PageNo())
		if rodape != "" {
			txt = rodape + "  ·  " + txt
		}
		p.CellFormat(0, 8, tr(txt), "", 0, "C", false, 0, "")
	})
	p.AddPage()
	larg, _ := p.GetPageSize()
	util := larg - 40

	if q := optStr(t, "qr", ""); q != "" {
		if c, err := qr.Encode(q, qr.M); err == nil {
			p.RegisterImageOptionsReader("qr", fpdf.ImageOptions{ImageType: "PNG"}, bytes.NewReader(c.PNG()))
			p.ImageOptions("qr", larg-20-32, 18, 32, 32, false, fpdf.ImageOptions{ImageType: "PNG"}, 0, "")
			util -= 36
		}
	}
	p.SetTextColor(20, 30, 35)
	p.SetFont("Helvetica", "B", 20)
	p.MultiCell(util, 9, tr(optStr(t, "titulo", "Documento")), "", "L", false)
	if st := optStr(t, "subtitulo", ""); st != "" {
		p.SetFont("Helvetica", "", 11)
		p.SetTextColor(90, 100, 105)
		p.MultiCell(util, 6, tr(st), "", "L", false)
	}
	p.SetTextColor(20, 30, 35)
	if p.GetY() < 54 && optStr(t, "qr", "") != "" {
		p.SetY(54)
	}
	p.Ln(4)

	for _, linha := range strings.Split(strings.ReplaceAll(optStr(t, "texto", ""), "\r", ""), "\n") {
		l := strings.TrimSpace(linha)
		switch {
		case l == "":
			p.Ln(3)
		case strings.HasPrefix(l, "## ") || strings.HasPrefix(l, "# "):
			p.Ln(2)
			p.SetFont("Helvetica", "B", 13)
			p.MultiCell(0, 7, tr(strings.TrimLeft(l, "# ")), "", "L", false)
			p.Ln(1)
		case strings.HasPrefix(l, "- ") || strings.HasPrefix(l, "* "):
			p.SetFont("Helvetica", "", 11)
			x := p.GetX()
			p.CellFormat(6, 6, tr("•"), "", 0, "L", false, 0, "")
			p.MultiCell(0, 6, tr(l[2:]), "", "L", false)
			p.SetX(x)
		case strings.HasPrefix(l, "**") && strings.HasSuffix(l, "**") && len(l) > 4:
			p.SetFont("Helvetica", "B", 11)
			p.MultiCell(0, 6, tr(strings.Trim(l, "*")), "", "L", false)
		default:
			p.SetFont("Helvetica", "", 11)
			p.MultiCell(0, 6, tr(l), "", "J", false)
		}
	}

	if tab, ok := tLookup(t, "tabela").(*lang.List); ok && len(tab.Items) > 0 {
		p.Ln(4)
		ncol := 0
		for _, r := range tab.Items {
			if l, ok := r.(*lang.List); ok && len(l.Items) > ncol {
				ncol = len(l.Items)
			}
		}
		if ncol > 0 {
			w := (larg - 40) / float64(ncol)
			for i, r := range tab.Items {
				l, ok := r.(*lang.List)
				if !ok {
					continue
				}
				if i == 0 {
					p.SetFont("Helvetica", "B", 10)
					p.SetFillColor(31, 42, 46)
					p.SetTextColor(255, 255, 255)
				} else {
					p.SetFont("Helvetica", "", 10)
					p.SetTextColor(20, 30, 35)
					if i%2 == 0 {
						p.SetFillColor(242, 244, 245)
					} else {
						p.SetFillColor(255, 255, 255)
					}
				}
				for c := 0; c < ncol; c++ {
					v := ""
					if c < len(l.Items) {
						v = lang.Str(l.Items[c])
					}
					p.CellFormat(w, 8, tr(v), "", 0, "L", true, 0, "")
				}
				p.Ln(-1)
			}
		}
	}
	p.Ln(6)
	p.SetFont("Helvetica", "", 8)
	p.SetTextColor(120, 120, 120)
	p.CellFormat(0, 5, tr("Gerado em "+time.Now().Format("02/01/2006 15:04")), "", 0, "R", false, 0, "")
	var buf bytes.Buffer
	if err := p.Output(&buf); err != nil {
		return nil, fmt.Errorf("pdf: %w", err)
	}
	return buf.Bytes(), nil
}

func tLookup(t *lang.Table, k string) lang.Value {
	v, _ := t.Get(k)
	return v
}

// mandarArquivo responde com o arquivo de um halt "arquivo" (pdf()).
func (s *Server) mandarArquivo(rq *request, h halt) error {
	rq.saveSession()
	w := rq.w
	w.Header().Set("Content-Type", h.mime)
	w.Header().Set("Content-Disposition", h.to)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "private, no-store")
	w.WriteHeader(http.StatusOK)
	_, err := w.Write(h.body)
	return err
}
