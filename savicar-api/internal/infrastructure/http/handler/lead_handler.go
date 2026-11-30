package handler

import (
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/gin-gonic/gin"

	"savicar-api/internal/infrastructure/erroralert"
)

const (
	leadMaxFieldLen   = 100
	leadPerIPLimit    = 5   // submissions per IP per window
	leadGlobalLimit   = 60  // submissions overall per window
	leadWindow        = time.Hour
	leadMaxChallenges = 5
)

// LeadHandler receives the landing-page contact form and forwards it to the
// support WhatsApp number through the Evolution API. The route is public (the
// landing page has no login), so it is protected by a honeypot field, strict
// validation and an in-memory rate limit instead of a JWT.
type LeadHandler struct {
	sender *erroralert.Sender

	mu     sync.Mutex
	perIP  map[string][]time.Time
	global []time.Time
}

func NewLeadHandler(sender *erroralert.Sender) *LeadHandler {
	return &LeadHandler{sender: sender, perIP: make(map[string][]time.Time)}
}

// RegisterPublicRoutes registers the lead endpoint outside the authenticated group.
func (h *LeadHandler) RegisterPublicRoutes(r *gin.Engine) {
	r.POST("/public/leads", h.create)
}

type leadRequest struct {
	Name       string   `json:"name"`
	Shop       string   `json:"shop"`
	Phone      string   `json:"phone"`
	Challenges []string `json:"challenges"`
	Website    string   `json:"website"` // honeypot: real users never fill it
}

var leadChallengeLabels = map[string]string{
	"estoque":     "Organizar o estoque de peças",
	"financeiro":  "Controlar quem pagou / Financeiro",
	"agendamento": "Agendamentos e Ordens de Serviço",
}

// @Summary     Landing page lead (public)
// @Tags        public
// @Accept      json
// @Produce     json
// @Param       body body leadRequest true "Lead"
// @Success     200  {object} map[string]bool
// @Failure     400  {object} map[string]string
// @Failure     429  {object} map[string]string
// @Failure     502  {object} map[string]string
// @Router      /public/leads [post]
func (h *LeadHandler) create(c *gin.Context) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 8<<10)
	var req leadRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid body"})
		return
	}

	// Honeypot filled in: pretend it worked so bots do not adapt.
	if strings.TrimSpace(req.Website) != "" {
		c.JSON(http.StatusOK, gin.H{"ok": true})
		return
	}

	name := cleanLeadText(req.Name)
	shop := cleanLeadText(req.Shop)
	phone := normalizeLeadPhone(req.Phone)
	if name == "" || shop == "" || phone == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "name, shop and a valid phone are required"})
		return
	}

	var challenges []string
	for _, k := range req.Challenges {
		if label, ok := leadChallengeLabels[k]; ok && len(challenges) < leadMaxChallenges {
			challenges = append(challenges, label)
		}
	}

	ip := leadClientIP(c)
	if !h.allow(ip) {
		c.JSON(http.StatusTooManyRequests, gin.H{"error": "too many requests, try again later"})
		return
	}

	if !h.sender.SendText(formatLeadMessage(name, shop, phone, challenges)) {
		slog.Warn("lead: could not deliver to whatsapp", slog.String("ip", ip))
		c.JSON(http.StatusBadGateway, gin.H{"error": "could not deliver the message"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

// allow applies the per-IP and global sliding-window limits.
func (h *LeadHandler) allow(ip string) bool {
	now := time.Now()
	cutoff := now.Add(-leadWindow)

	h.mu.Lock()
	defer h.mu.Unlock()

	h.global = pruneBefore(h.global, cutoff)
	hits := pruneBefore(h.perIP[ip], cutoff)
	if len(hits) >= leadPerIPLimit || len(h.global) >= leadGlobalLimit {
		h.perIP[ip] = hits
		return false
	}
	h.perIP[ip] = append(hits, now)
	h.global = append(h.global, now)

	// Keep the map from growing forever with one-off visitors.
	if len(h.perIP) > 5000 {
		for k, v := range h.perIP {
			if v = pruneBefore(v, cutoff); len(v) == 0 {
				delete(h.perIP, k)
			} else {
				h.perIP[k] = v
			}
		}
	}
	return true
}

func pruneBefore(ts []time.Time, cutoff time.Time) []time.Time {
	i := 0
	for i < len(ts) && ts[i].Before(cutoff) {
		i++
	}
	return ts[i:]
}

// leadClientIP prefers the header Cloudflare sets; behind the tunnel the TCP
// peer is always the local cloudflared process.
func leadClientIP(c *gin.Context) string {
	if ip := strings.TrimSpace(c.GetHeader("CF-Connecting-IP")); ip != "" {
		return ip
	}
	return c.ClientIP()
}

// cleanLeadText drops control characters (so nothing can break the message
// layout), collapses whitespace and caps the length.
func cleanLeadText(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, s)
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > leadMaxFieldLen {
		s = string(r[:leadMaxFieldLen])
	}
	return s
}

// normalizeLeadPhone returns digits with the 55 country code, or "" when the
// number cannot be a Brazilian landline/mobile with area code.
func normalizeLeadPhone(p string) string {
	var b strings.Builder
	for _, r := range p {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	d := b.String()
	if len(d) == 10 || len(d) == 11 {
		d = "55" + d
	}
	if len(d) < 12 || len(d) > 13 || !strings.HasPrefix(d, "55") {
		return ""
	}
	return d
}

func formatLeadMessage(name, shop, phone string, challenges []string) string {
	var b strings.Builder
	b.WriteString("🟢 *Novo contato pela landing page*\n")
	fmt.Fprintf(&b, "*Nome:* %s\n", name)
	fmt.Fprintf(&b, "*Oficina:* %s\n", shop)
	fmt.Fprintf(&b, "*WhatsApp:* %s\n", formatLeadPhone(phone))
	if len(challenges) > 0 {
		fmt.Fprintf(&b, "*Maior desafio:* %s\n", strings.Join(challenges, ", "))
	}
	fmt.Fprintf(&b, "Responder: https://wa.me/%s", phone)
	return b.String()
}

// formatLeadPhone renders 5547999998888 as +55 (47) 99999-8888.
func formatLeadPhone(p string) string {
	area, num := p[2:4], p[4:]
	cut := len(num) - 4
	return fmt.Sprintf("+55 (%s) %s-%s", area, num[:cut], num[cut:])
}
