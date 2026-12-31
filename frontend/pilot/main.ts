import { createApp, h } from 'vue'
import PilotJourney from './PilotJourney.vue'
import ReviewScreens from './ReviewScreens.vue'
import { readRecord } from './record'

const host = document.getElementById('pilot')!
const revision = host.dataset.revision || ''
const frame = document.querySelector<HTMLTemplateElement>('template#minka-record')
async function mount() {
  if (!frame) return createApp(PilotJourney, { revision }).mount(host)
  const proof = await readRecord(frame.content.textContent ?? '', frame.dataset.sha256 ?? '', revision).catch(
    () => null,
  )
  frame.remove()
  if (!proof) {
    host.textContent =
      'Console evidence unavailable. Check the original file. / No se pudo verificar el registro. Comprueba el archivo original.'
    host.setAttribute('role', 'alert')
    host.id = 'notices-failed'
    return
  }
  createApp({
    render: () =>
      h(
        PilotJourney,
        { revision },
        {
          tour: (args: { language: 'en' | 'es'; slide: string; back: () => void }) =>
            h(ReviewScreens, { ...args, proof }),
        },
      ),
  }).mount(host)
}
void mount()
