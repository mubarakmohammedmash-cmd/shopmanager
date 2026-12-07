import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import './index.css'
import Gate from './Gate.jsx'
import './fix.css'

const theme =
  localStorage.getItem('theme') ||
  (window.matchMedia('(prefers-color-scheme: dark)').matches ? 'dark' : 'light')
document.documentElement.setAttribute('data-theme', theme)

const systemColorScheme = window.matchMedia('(prefers-color-scheme: dark)')
systemColorScheme.addEventListener('change', (event) => {
  if (!localStorage.getItem('theme')) {
    document.documentElement.setAttribute('data-theme', event.matches ? 'dark' : 'light')
  }
})

createRoot(document.getElementById('root')).render(
  <StrictMode>
    <Gate />
  </StrictMode>,
)
