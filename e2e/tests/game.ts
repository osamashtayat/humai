// Steps every smoke test shares, written against what a player sees (labels and button names), not the markup.
import { type Browser, type Page, expect } from '@playwright/test'

/** The earliest moment a player may ask to vote early is 45 s into the round (D11); allow for pairing and slack. */
export const GUESS_UNLOCK_MS = 70_000

/** A new player in their own browser context, seen by the server as coming from ip (via X-Forwarded-For). */
export async function newPlayer(browser: Browser, ip: string): Promise<Page> {
  const context = await browser.newContext({ extraHTTPHeaders: { 'X-Forwarded-For': ip } })
  return context.newPage()
}

/** From the landing page: confirm the age and start searching. */
export async function findSession(page: Page) {
  await page.goto('/')
  await page.getByLabel("I'm 18 or older").check()
  await page.getByRole('button', { name: 'Find my session' }).click()
}

/** Wait for the chat room: the composer is there once the round has started. */
export async function waitForRound(page: Page, timeout = 30_000) {
  await expect(page.getByLabel('Message')).toBeEnabled({ timeout })
}

/** Send one chat message and wait until it shows in the player's own conversation. */
export async function send(page: Page, text: string) {
  await page.getByLabel('Message').fill(text)
  await page.getByRole('button', { name: 'Send' }).click()
  await expect(page.getByLabel('Conversation').getByText(text)).toBeVisible()
}

/** Ask to vote early once the button unlocks (45 s and two messages each). */
export async function guessEarly(page: Page) {
  const ready = page.getByRole('button', { name: "I'm ready to guess" })
  await expect(ready).toBeEnabled({ timeout: GUESS_UNLOCK_MS })
  await ready.click()
}

/** On the vote screen, pick guess. */
export async function vote(page: Page, guess: 'Human' | 'AI') {
  const group = page.getByRole('group', { name: 'Your guess' })
  await expect(group).toBeVisible()
  await group.getByRole('button', { name: new RegExp(`^(✓ )?${guess}\\b`) }).click()
}

/** The reveal names the partner kind. */
export async function expectReveal(page: Page, partner: 'a human.' | 'an AI.') {
  await expect(page.getByText('Your partner was')).toBeVisible()
  await expect(page.getByRole('heading', { name: partner })).toBeVisible()
}

/** The partner's messages in the conversation (the typing dots excluded). */
export function partnerMessages(page: Page) {
  return page.getByLabel('Conversation').locator('li.bubble.partner:not(.typing)')
}
