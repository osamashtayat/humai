// One browser plays against the scripted fake bot (AI_PROVIDER=fake, AI_TARGET_SHARE=1 on this server).
import { expect, test } from '@playwright/test'
import { GUESS_UNLOCK_MS, expectReveal, findSession, guessEarly, newPlayer, partnerMessages, send, vote, waitForRound } from './game'

test('a lone player chats with the fake bot, votes and sees "an AI"', async ({ browser }) => {
  const player = await newPlayer(browser, '203.0.113.30')
  await findSession(player)
  await waitForRound(player)

  // The bot answers each burst of messages, so two exchanges give the two messages each that the early guess needs.
  await send(player, 'hello')
  await expect(partnerMessages(player)).not.toHaveCount(0, { timeout: 20_000 })
  const afterFirst = await partnerMessages(player).count()
  await send(player, 'where are you from?')
  await expect(partnerMessages(player)).not.toHaveCount(afterFirst, { timeout: 20_000 })

  // The fake bot sometimes leaves late in the round (D13), which opens the vote by itself.
  const voteGroup = player.getByRole('group', { name: 'Your guess' })
  const ready = player.getByRole('button', { name: "I'm ready to guess" })
  await expect(voteGroup.or(ready.and(player.locator('button:enabled')))).toBeVisible({ timeout: GUESS_UNLOCK_MS })
  if (await ready.isVisible()) await guessEarly(player)
  await vote(player, 'AI')
  await expectReveal(player, 'an AI.')
  await expect(player.getByText('You guessed AI. Right.')).toBeVisible()
})
