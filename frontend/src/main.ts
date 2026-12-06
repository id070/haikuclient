import '@fontsource/onest/400.css'
import '@fontsource/onest/500.css'
import '@fontsource/onest/600.css'
import '@fontsource/onest/700.css'
// Addresses, servers and the masked list; ASCII only, so the latin subset.
import '@fontsource/jetbrains-mono/latin-400.css'
import './style.css'
import { mount } from 'svelte'
import App from './App.svelte'

const app = mount(App, { target: document.getElementById('app')! })

export default app
