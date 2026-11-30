// Navbar scroll effect
const navbar = document.getElementById('navbar');
window.addEventListener('scroll', () => {
  navbar.classList.toggle('scrolled', window.scrollY > 40);
});

// Mobile hamburger
const hamburger = document.getElementById('hamburger');
const navLinks = document.getElementById('nav-links');
hamburger.addEventListener('click', () => {
  navLinks.classList.toggle('open');
});
document.addEventListener('click', (e) => {
  if (!navbar.contains(e.target)) navLinks.classList.remove('open');
});

// Phone number mask
const phoneInput = document.getElementById('phone');
phoneInput.addEventListener('input', () => {
  let v = phoneInput.value.replace(/\D/g, '');
  if (v.length <= 10) {
    v = v.replace(/^(\d{2})(\d{4})(\d{0,4})/, '($1) $2-$3');
  } else {
    v = v.replace(/^(\d{2})(\d{5})(\d{0,4})/, '($1) $2-$3');
  }
  phoneInput.value = v;
});

// Lead form submission
const form = document.getElementById('lead-form');
const formSuccess = document.getElementById('form-success');
const API_LEADS_URL = 'https://app.savicar.com.br/public/leads';
const WHATSAPP_NUMBER = '5547933880475';
const CHALLENGE_LABELS = {
  estoque: 'Organizar o estoque de peças',
  financeiro: 'Controlar quem pagou / Financeiro',
  agendamento: 'Agendamentos e Ordens de Serviço',
};

// Fallback when the API is unreachable: let the visitor send the message themselves.
function showWhatsAppFallback(data) {
  const challenges = data.getAll('challenge').map(v => CHALLENGE_LABELS[v] || v);
  const lines = [
    'Olá! Quero conhecer o Savicar.',
    '',
    `Nome: ${data.get('name')}`,
    `Oficina: ${data.get('shop')}`,
    `WhatsApp: ${data.get('phone')}`,
  ];
  if (challenges.length) lines.push(`Maior desafio: ${challenges.join(', ')}`);
  const url = `https://wa.me/${WHATSAPP_NUMBER}?text=${encodeURIComponent(lines.join('\n'))}`;
  formSuccess.querySelector('h3').textContent = 'Quase lá!';
  formSuccess.querySelector('p').innerHTML =
    'Não conseguimos enviar automaticamente. Toque no botão abaixo para falar com a gente pelo WhatsApp.' +
    `<br><br><a class="btn btn--primary" href="${url}" target="_blank" rel="noopener">Abrir WhatsApp</a>`;
}

form.addEventListener('submit', async (e) => {
  e.preventDefault();
  const data = new FormData(form);
  const submitBtn = form.querySelector('button[type="submit"]');
  submitBtn.disabled = true;

  let delivered = false;
  try {
    const res = await fetch(API_LEADS_URL, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({
        name: data.get('name'),
        shop: data.get('shop'),
        phone: data.get('phone'),
        challenges: data.getAll('challenge'),
        website: data.get('website') || '',
      }),
    });
    delivered = res.ok;
  } catch (_) {
    delivered = false;
  }

  if (!delivered) showWhatsAppFallback(data);
  form.style.display = 'none';
  formSuccess.classList.add('visible');
});

// Animate elements on scroll
const observer = new IntersectionObserver((entries) => {
  entries.forEach(entry => {
    if (entry.isIntersecting) {
      entry.target.style.opacity = '1';
      entry.target.style.transform = 'translateY(0)';
    }
  });
}, { threshold: 0.1 });

document.querySelectorAll('.process__step, .custom-card, .finance-card').forEach(el => {
  el.style.opacity = '0';
  el.style.transform = 'translateY(20px)';
  el.style.transition = 'opacity .5s ease, transform .5s ease';
  observer.observe(el);
});
