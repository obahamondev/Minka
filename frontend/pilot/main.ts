import { createApp } from 'vue'
import PilotJourney from './PilotJourney.vue'

const host = document.getElementById('pilot')!
createApp(PilotJourney, { revision: host.dataset.revision }).mount(host)
