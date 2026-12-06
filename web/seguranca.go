package web

import (
	"strings"
	"time"

	"github.com/pquerna/otp"
	"github.com/pquerna/otp/totp"
)

// Login em duas etapas do dono do painel (TOTP, RFC 6238), com a biblioteca
// pquerna/otp (Apache-2.0). Funciona com Google Authenticator, Microsoft
// Authenticator, Authy, 2FAS... O segredo fica no banco do site; o código de
// 6 dígitos muda a cada 30 s e cada código só vale uma vez.

const (
	meta2FA         = "admin_2fa"          // segredo ativo (base32)
	meta2FAPendente = "admin_2fa_pendente" // segredo esperando confirmação
	meta2FAUltimo   = "admin_2fa_ultimo"   // último código aceito + hora (contra reuso)
)

func (s *Server) tem2FA() bool { return s.Store.Meta(meta2FA) != "" }

// confere2FA valida o código contra o segredo, aceitando 30 s de diferença de
// relógio, e recusa o mesmo código duas vezes seguidas.
func (s *Server) confere2FA(segredo, codigo string) bool {
	codigo = strings.ReplaceAll(strings.TrimSpace(codigo), " ", "")
	if segredo == "" || len(codigo) != 6 {
		return false
	}
	ok, _ := totp.ValidateCustom(codigo, segredo, time.Now(), totp.ValidateOpts{Period: 30, Skew: 1, Digits: otp.DigitsSix, Algorithm: otp.AlgorithmSHA1})
	if !ok {
		return false
	}
	if u := s.Store.Meta(meta2FAUltimo); strings.HasPrefix(u, codigo+"@") {
		if t, err := time.Parse(time.RFC3339, strings.TrimPrefix(u, codigo+"@")); err == nil && time.Since(t) < 2*time.Minute {
			return false
		}
	}
	_ = s.Store.SetMeta(meta2FAUltimo, codigo+"@"+time.Now().Format(time.RFC3339))
	return true
}

// segurancaPage é /_admin/seguranca: ligar ou desligar o login em duas etapas.
func (a *adminPage) segurancaPage(post bool) error {
	s, r := a.s, a.rq.r
	msg, ok := "", ""
	if post {
		cod := r.PostForm.Get("codigo")
		switch r.PostForm.Get("acao") {
		case "ativar":
			if s.confere2FA(segredoDe(s.Store.Meta(meta2FAPendente)), cod) {
				_ = s.Store.SetMeta(meta2FA, s.Store.Meta(meta2FAPendente))
				_ = s.Store.SetMeta(meta2FAPendente, "")
				ok = "Pronto: o login em duas etapas está ligado. Na próxima entrada, o painel pede o código do aplicativo."
			} else {
				msg = "Código errado. Confira se o relógio do celular está certo e digite o código que aparece agora."
			}
		case "desativar":
			if s.confere2FA(s.segredo2FA(), cod) {
				_ = s.Store.SetMeta(meta2FA, "")
				ok = "O login em duas etapas foi desligado."
			} else {
				msg = "Código errado: para desligar, digite o código atual do aplicativo."
			}
		}
	}
	var b strings.Builder
	b.WriteString(errP(msg))
	if ok != "" {
		b.WriteString(`<p class="ok">` + esc(ok) + `</p>`)
	}
	b.WriteString(`<h2>Login em duas etapas</h2>`)
	if s.tem2FA() {
		b.WriteString(`<p><b>Ligado.</b> Para entrar no painel como dono, além da senha é preciso o código de 6 dígitos do aplicativo no celular.</p>` +
			`<form method="post" class="row">` + a.tok() + `<input type="hidden" name="acao" value="desativar">` +
			`<input name="codigo" inputmode="numeric" pattern="[0-9 ]{6,7}" maxlength="7" placeholder="Código atual" required autocomplete="one-time-code"><button class="ghost">Desligar</button></form>`)
		return a.out("Segurança", b.String(), true)
	}
	pend := s.Store.Meta(meta2FAPendente)
	var chave *otp.Key
	var err error
	if pend != "" {
		chave, err = otp.NewKeyFromURL(pend)
	}
	if pend == "" || err != nil {
		nome := "painel"
		if st := a.site(); st != nil && st.Config["nome"] != "" {
			nome = st.Config["nome"]
		}
		chave, err = totp.Generate(totp.GenerateOpts{Issuer: "3-Brachidium", AccountName: nome})
		if err != nil {
			return err
		}
		_ = s.Store.SetMeta(meta2FAPendente, chave.URL())
	}
	qr, _ := QRCodeSVG(chave.URL())
	b.WriteString(`<p>Com o login em duas etapas, quem descobrir a senha do painel ainda não consegue entrar: falta o código que só aparece no seu celular.</p>` +
		`<ol><li>Instale um aplicativo autenticador (Google Authenticator, Microsoft Authenticator, Authy ou 2FAS).</li>` +
		`<li>No aplicativo, toque em adicionar e leia este QR Code:</li></ol>` +
		`<div style="width:200px;height:200px;margin:8px 0 12px">` + qr + `</div>` +
		`<p class="muted">Sem câmera? Digite a chave: <code>` + esc(chave.Secret()) + `</code></p>` +
		`<p>3. Digite o código de 6 dígitos que o aplicativo mostra:</p>` +
		`<form method="post" class="row">` + a.tok() + `<input type="hidden" name="acao" value="ativar">` +
		`<input name="codigo" inputmode="numeric" pattern="[0-9 ]{6,7}" maxlength="7" placeholder="123456" required autocomplete="one-time-code"><button>Ligar</button></form>`)
	return a.out("Segurança", b.String(), true)
}

// segredo2FA devolve o segredo ativo (otpauth:// guardado) em base32.
func (s *Server) segredo2FA() string {
	return segredoDe(s.Store.Meta(meta2FA))
}

func segredoDe(u string) string {
	k, err := otp.NewKeyFromURL(u)
	if err != nil {
		return ""
	}
	return k.Secret()
}
