package agent

// Log matnini maskalaş (Go): remote/logs.sh dagi log_tozala naqşlari bilan bir xil. Server loglari serverning özida
// maskalanadi; Graylog javobi esa agentga xom keladi va şu yerda maskalanadi (serverdagi sirlar röyxati Graylog
// proyektlarida yöq — asosiy himoya log-read.conf dagi oq röyxat).

import "regexp"

type maskRule struct {
	re   *regexp.Regexp
	repl string
}

var (
	// secretMasks — doim: token, JWT, URL dagi login:parol, cookie, kalit=qiymat sirlar, OTP kod, sörov parametrlari, karta.
	secretMasks = []maskRule{
		{regexp.MustCompile(`(?i)(bearer|basic)\s+[A-Za-z0-9._~+/=-]{8,}`), "$1 ***"},
		{regexp.MustCompile(`eyJ[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]*`), "***jwt***"},
		{regexp.MustCompile(`([A-Za-z][A-Za-z0-9+.-]*://)[^/:@\s"']+:[^/@\s"']+@`), "${1}***:***@"},
		{regexp.MustCompile(`(?i)((set-)?cookie["']?\s*[:=]\s*)[^"]*`), "${1}***"},
		{regexp.MustCompile(`(?i)([A-Za-z0-9_.-]*(pass(word|wd)?|pwd|secret|token|api[_-]?key|apikey|access[_-]?key|private[_-]?key|authorization|session(id)?|otp|pin|sms[_-]?code|verif(y|ication)[_-]?code|confirm(ation)?[_-]?code|signature|salt|hash)["']?\s*[:=]\s*["']?)[^"'&,;\s}]+`), "${1}***"},
		{regexp.MustCompile(`(?i)(code["']?\s*[:=]\s*["']?)[0-9]{4,8}\b`), "${1}***"},
		{regexp.MustCompile(`([?&][A-Za-z0-9_.%-]{1,64}=)[^&\s"'#]+`), "${1}***"},
		{regexp.MustCompile(`\b[0-9]{4}[ -]?[0-9]{4}[ -]?[0-9]{4}[ -]?[0-9]{4}\b`), "****card****"},
	}
	// piiMasks — full_pii bölmasa: telefon (998XX***YY; xalqaro +XXXX***YY; telefon nomli maydonda 7+ raqam XXXX***YY,
	// bölgiçli 77-311-34-54 — 77***), email, IPv4 ning oxirgi qismi.
	piiMasks = []maskRule{
		{regexp.MustCompile(`(\+?998)[ -]?\(?([0-9]{2})\)?[ -]?[0-9]{3}[ -]?[0-9]{2}[ -]?([0-9]{2})\b`), "${1}${2}***${3}"},
		{regexp.MustCompile(`\+([1-9][0-9]{3})[0-9]{2,9}([0-9]{2})\b`), "+${1}***${2}"},
		{regexp.MustCompile(`(?i)(\b(to|msisdn|recipient|mobile|tel|telephone|[A-Za-z0-9_]*phone[A-Za-z0-9_]*)["']?\s*[:=]\s*["']?)\+?([0-9]{4})[0-9]{1,9}([0-9]{2})\b`), "${1}${3}***${4}"},
		{regexp.MustCompile(`(?i)(\b(to|msisdn|recipient|mobile|tel|telephone|[A-Za-z0-9_]*phone[A-Za-z0-9_]*)["']?\s*[:=]\s*["']?)\+?\(?([0-9]{1,4})\)?([ -]\(?[0-9]{1,4}\)?){2,6}\b`), "${1}${3}***"},
		{regexp.MustCompile(`\b([A-Za-z0-9])[A-Za-z0-9._%+-]*@([A-Za-z0-9-]+\.[A-Za-z0-9.-]*[A-Za-z])`), "${1}***@${2}"},
		{regexp.MustCompile(`\b([0-9]{1,3}\.[0-9]{1,3}\.[0-9]{1,3})\.[0-9]{1,3}\b`), "${1}.x"},
	}
)

// maskLog — sirlar va (fullPII bölmasa) şaxsiy maʼlumot maskalangan matn.
func maskLog(s string, fullPII bool) string {
	for _, m := range secretMasks {
		s = m.re.ReplaceAllString(s, m.repl)
	}
	if !fullPII {
		for _, m := range piiMasks {
			s = m.re.ReplaceAllString(s, m.repl)
		}
	}
	return s
}
