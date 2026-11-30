import type { Client } from '@openfeature/web-sdk'
import { esc } from './util'

// Your scratch area. This runs every time the flags or the context change, so you can
// pretend to be an app that reacts to flags. Change anything you like; Vite reloads on save.
export function playground(client: Client, el: HTMLElement) {
  const newCheckout = client.getBooleanValue('new-checkout', false)
  const banner = client.getStringValue('banner-text', '')

  el.innerHTML = `
    ${banner ? `<div class="banner">${esc(banner)}</div>` : ''}
    <div class="checkout ${newCheckout ? 'new' : 'old'}">
      <strong>${newCheckout ? 'New checkout' : 'Classic checkout'}</strong>
      <span class="muted">new-checkout = ${newCheckout}</span>
      <button>${newCheckout ? 'Pay with one click' : 'Continue to payment'}</button>
    </div>
  `
}
