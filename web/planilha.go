package web

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/Nanofylium/probable-plant/lang"
	"github.com/xuri/excelize/v2"
)

// Exportar para Excel (.xlsx) com a biblioteca excelize (BSD-3-Clause):
// cabeçalho com os nomes dos campos do painel, números como números, datas
// como datas, filtro e primeira linha congelada. Só o dono (dados pessoais).
func (a *adminPage) xlsx(c string) error {
	if !ValidCol(c) {
		a.s.simple(a.rq, 400, "Coleção inválida", "")
		return nil
	}
	var rows []*lang.Table
	for _, r := range a.s.Store.All(c, 0) {
		rows = append(rows, r.ToValue())
	}
	keys := append([]string{"id", "created_at"}, fieldKeys(rows, map[string]bool{"id": true, "created_at": true, "updated_at": true})...)
	rotulo := map[string]string{"id": "Nº", "created_at": "Criado em"}
	titulo := c
	if st := a.site(); st != nil {
		if ct := st.Content(c); ct != nil {
			titulo = ct.Title
			// colunas na ordem do formulário do painel; o resto depois
			ordem := []string{"id", "created_at"}
			visto := map[string]bool{"id": true, "created_at": true}
			for _, f := range ct.Fields {
				if f.Label != "" {
					rotulo[f.Name] = f.Label
				}
				if !visto[f.Name] {
					ordem, visto[f.Name] = append(ordem, f.Name), true
				}
			}
			for _, k := range keys {
				if !visto[k] {
					ordem, visto[k] = append(ordem, k), true
				}
			}
			keys = ordem
		}
	}
	b, err := planilhaXLSX(titulo, keys, rotulo, rows)
	if err != nil {
		return err
	}
	w := a.rq.w
	a.rq.saveSession()
	w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s-%s.xlsx"`, c, time.Now().Format("2006-01-02")))
	_, err = w.Write(b)
	return err
}

func planilhaXLSX(titulo string, keys []string, rotulo map[string]string, rows []*lang.Table) ([]byte, error) {
	f := excelize.NewFile()
	defer f.Close()
	aba := strings.NewReplacer(":", " ", "\\", " ", "/", " ", "?", " ", "*", " ", "[", " ", "]", " ").Replace(titulo)
	if len([]rune(aba)) > 31 {
		aba = string([]rune(aba)[:31])
	}
	if strings.TrimSpace(aba) == "" {
		aba = "Dados"
	}
	if err := f.SetSheetName("Sheet1", aba); err != nil {
		return nil, err
	}
	cab, _ := f.NewStyle(&excelize.Style{Font: &excelize.Font{Bold: true, Color: "FFFFFF"}, Fill: excelize.Fill{Type: "pattern", Color: []string{"1F2A2E"}, Pattern: 1}})
	dataEst, _ := f.NewStyle(&excelize.Style{NumFmt: 22}) // d/m/aa h:mm
	for i, k := range keys {
		cel, _ := excelize.CoordinatesToCellName(i+1, 1)
		nome := rotulo[k]
		if nome == "" {
			nome = k
		}
		f.SetCellValue(aba, cel, nome)
		col, _ := excelize.ColumnNumberToName(i + 1)
		f.SetColWidth(aba, col, col, 18)
	}
	ult, _ := excelize.CoordinatesToCellName(len(keys), 1)
	f.SetCellStyle(aba, "A1", ult, cab)
	for r, t := range rows {
		for i, k := range keys {
			cel, _ := excelize.CoordinatesToCellName(i+1, r+2)
			v, _ := t.Get(k)
			switch x := v.(type) {
			case int64:
				f.SetCellValue(aba, cel, x)
			case float64:
				f.SetCellValue(aba, cel, x)
			case bool:
				f.SetCellValue(aba, cel, map[bool]string{true: "sim", false: "não"}[x])
			default:
				s := cell(v)
				if tm, ok := quandoPlanilha(s); ok {
					f.SetCellValue(aba, cel, tm)
					f.SetCellStyle(aba, cel, cel, dataEst)
					continue
				}
				// número de verdade; telefone, CEP e CPF (longos ou com zero à esquerda) ficam texto
				if n, err := strconv.ParseFloat(s, 64); err == nil && (s == "0" || !strings.HasPrefix(s, "0") && (len(s) <= 9 || strings.Contains(s, "."))) {
					f.SetCellValue(aba, cel, n)
					continue
				}
				f.SetCellStr(aba, cel, s) // texto puro: "=..." não vira fórmula
			}
		}
	}
	fim, _ := excelize.CoordinatesToCellName(len(keys), len(rows)+1)
	_ = f.AutoFilter(aba, "A1:"+fim, nil)
	_ = f.SetPanes(aba, &excelize.Panes{Freeze: true, Split: false, XSplit: 0, YSplit: 1, TopLeftCell: "A2", ActivePane: "bottomLeft"})
	buf, err := f.WriteToBuffer()
	if err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func quandoPlanilha(s string) (time.Time, bool) {
	for _, l := range []string{"2006-01-02 15:04:05", "2006-01-02T15:04", "2006-01-02"} {
		if len(s) == len(l) {
			if t, err := time.Parse(l, s); err == nil {
				return t, true
			}
		}
	}
	return time.Time{}, false
}
