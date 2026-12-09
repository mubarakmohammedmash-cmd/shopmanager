import { useEffect, useRef, useState } from 'react'
import { api } from './api.js'
import './Assistant.css'

export default function Assistant() {
  const [status, setStatus] = useState(null)
  const [messages, setMessages] = useState([])
  const [message, setMessage] = useState('')
  const [busy, setBusy] = useState(false)
  const [listening, setListening] = useState(false)
  const [voiceName, setVoiceName] = useState('')
  const [voices, setVoices] = useState([])
  const recognitionRef = useRef(null)

  useEffect(() => {
    api('/assistant/status').then(setStatus).catch(() => setStatus({ enabled: false }))

    const loadVoices = () => {
      const available = window.speechSynthesis?.getVoices?.() || []
      setVoices(available)
    }
    loadVoices()
    window.speechSynthesis?.addEventListener?.('voiceschanged', loadVoices)
    return () => window.speechSynthesis?.removeEventListener?.('voiceschanged', loadVoices)
  }, [])

  function speak(text) {
    if (!window.speechSynthesis) return
    window.speechSynthesis.cancel()
    const utterance = new SpeechSynthesisUtterance(text)
    const selected = voices.find((voice) => voice.name === voiceName)
    if (selected) utterance.voice = selected
    utterance.rate = 1
    utterance.pitch = 1
    window.speechSynthesis.speak(utterance)
  }

  function toggleListening() {
    const Recognition = window.SpeechRecognition || window.webkitSpeechRecognition
    if (!Recognition) {
      setMessages((current) => [...current, { role: 'assistant', text: 'Voice input is not supported by this browser. Use Chrome or Edge.' }])
      return
    }
    if (listening) {
      recognitionRef.current?.stop()
      setListening(false)
      return
    }
    const recognition = new Recognition()
    recognition.continuous = false
    recognition.interimResults = true
    recognition.lang = 'en-NG'
    recognition.onresult = (event) => {
      const transcript = Array.from(event.results).map((result) => result[0].transcript).join('')
      setMessage(transcript)
    }
    recognition.onend = () => setListening(false)
    recognition.onerror = () => setListening(false)
    recognitionRef.current = recognition
    recognition.start()
    setListening(true)
  }

  async function send(event) {
    event?.preventDefault()
    const text = message.trim()
    if (!text || busy) return
    setMessage('')
    setBusy(true)
    setMessages((current) => [...current, { role: 'user', text }])
    try {
      const result = await api('/assistant/chat', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ message: text }),
      })
      setMessages((current) => [...current, { role: 'assistant', text: result.answer }])
      speak(result.answer)
    } catch (error) {
      setMessages((current) => [...current, { role: 'assistant', text: error.message || 'The assistant could not respond.' }])
    } finally {
      setBusy(false)
    }
  }

  const voiceOptions = voices.slice(0, 4)

  return (
    <section className="assistant-shell">
      <header className="assistant-header">
        <div>
          <p className="assistant-eyebrow">Shop intelligence</p>
          <h1>AI Copilot</h1>
        </div>
        <span className={'assistant-status ' + (status?.enabled ? 'ready' : 'offline')}>
          {status?.enabled ? 'Ready' : 'Not configured'}
        </span>
      </header>

      <div className="assistant-layout">
        <aside className="assistant-settings">
          <label htmlFor="assistant-voice">Voice</label>
          <select id="assistant-voice" value={voiceName} onChange={(event) => setVoiceName(event.target.value)}>
            <option value="">Browser default</option>
            {voiceOptions.map((voice) => (
              <option key={voice.name} value={voice.name}>{voice.name}</option>
            ))}
          </select>
          <p>Ask for sales summaries, low-stock checks, expense reviews, or practical next steps.</p>
        </aside>

        <div className="assistant-chat">
          <div className="assistant-messages" aria-live="polite">
            {messages.length === 0 && (
              <div className="assistant-empty">
                <strong>What should we review?</strong>
                <span>Try: “Summarise today’s sales and flag restocks.”</span>
              </div>
            )}
            {messages.map((item, index) => (
              <div key={index} className={'assistant-message ' + item.role}>{item.text}</div>
            ))}
            {busy && <div className="assistant-message assistant">Thinking…</div>}
          </div>

          <form className="assistant-compose" onSubmit={send}>
            <button type="button" className={'voice-button ' + (listening ? 'listening' : '')} onClick={toggleListening} aria-label={listening ? 'Stop voice input' : 'Start voice input'}>
              {listening ? 'Stop' : 'Voice'}
            </button>
            <input
              value={message}
              onChange={(event) => setMessage(event.target.value)}
              placeholder="Ask the shop assistant…"
              aria-label="Message"
              disabled={busy}
            />
            <button type="submit" className="send-button" disabled={busy || !message.trim()}>Send</button>
          </form>
        </div>
      </div>
    </section>
  )
}
