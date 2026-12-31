import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import { InternationalizationProvider } from '@astryxdesign/core/i18n'
import vi from '@astryxdesign/core/locales/vi-VN.json'
import './index.css'
import App from './App.tsx'

createRoot(document.getElementById('root')!).render(
  <StrictMode>
    <InternationalizationProvider locale="vi-VN" messages={{ 'vi-VN': vi }}>
      <App />
    </InternationalizationProvider>
  </StrictMode>,
)
