import { createApp } from 'vue'
import { createPinia } from 'pinia'
import App from './App.vue'
import { feLogger } from './utils/fe_logger'
import './style.css'

feLogger.initGlobalHandlers()

const app = createApp(App)
app.use(createPinia())
app.mount('#app')
