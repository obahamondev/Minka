'use strict'
const data = TOURNAV
const el = (id) => document.getElementById(id)
const slides = Array.from(document.querySelectorAll('figure'))
let pos = 0
let lang = (navigator.language || '').toLowerCase().startsWith('es') ? 'es' : 'en'
let large = false
const tr = (en, es) => (lang === 'es' ? es : en)
const num = (n) => String(n).padStart(2, '0')
function render(focus = false) {
  document.documentElement.lang = lang
  document.documentElement.classList.toggle('expanded', large)
  const item = data[pos],
    ri = lang === 'es' ? 1 : 0
  el('title').textContent = item[3 + ri]
  el('caption').textContent = item[5 + ri]
  el('counter').textContent = tr('SCREEN', 'CAPTURA') + '  ' + num(pos + 1) + ' / ' + num(data.length)
  el('step').value = pos + 1
  el('step').max = data.length
  for (const code of ['en', 'es']) el(code).setAttribute('aria-pressed', String(code === lang))
  el('prev').disabled = pos === 0
  el('next').disabled = pos === data.length - 1
  el('select').value = String(pos)
  el('select').setAttribute('aria-label', tr('Choose a screen', 'Elegir captura'))
  el('size').textContent = large ? tr('Fit screen', 'Ajustar a pantalla') : tr('Enlarge', 'Ampliar')
  el('size').setAttribute('aria-pressed', String(large))
  slides.forEach((slide, i) => {
    slide.hidden = i !== pos
    slide.querySelector('img').alt = data[i][3 + ri]
    el('select').options[i].textContent = num(i + 1) + '   ' + data[i][1 + ri]
  })
  if (focus) window.scrollTo(0, 0)
}
function go(next) {
  if (next >= 0 && next < data.length) {
    pos = next
    render(true)
  }
}
function zoom() {
  large = !large
  render(false)
  if (large) slides[pos].scrollIntoView({ block: 'start' })
  else window.scrollTo(0, 0)
}
for (const l of ['en', 'es'])
  el(l).onclick = () => {
    lang = l
    render()
  }
el('size').onclick = zoom
el('prev').onclick = () => go(pos - 1)
el('next').onclick = () => go(pos + 1)
el('select').onchange = (e) => go(Number(e.target.value))
for (const img of document.querySelectorAll('figure img')) img.onclick = zoom
document.addEventListener('keydown', (e) => {
  if (
    e.defaultPrevented ||
    e.ctrlKey ||
    e.metaKey ||
    e.altKey ||
    (e.target instanceof HTMLSelectElement && e.key !== 'Escape')
  )
    return
  if (e.key === 'ArrowLeft') go(pos - 1)
  else if (e.key === 'ArrowRight') go(pos + 1)
  else if (e.key === 'Escape' && large) zoom()
  else return
  e.preventDefault()
})
render()
