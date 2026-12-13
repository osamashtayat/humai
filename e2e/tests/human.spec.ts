// Two browsers play a human↔human round: chat both ways, an early guess, the partner's vote, the reveal, play again.
import { expect, test } from '@playwright/test'
import { expectReveal, findSession, guessEarly, newPlayer, partnerMessages, send, vote, waitForRound } from './game'

test('two players chat, guess early, vote and see "a human"', async ({ browser }) => {
  const alice = await newPlayer(browser, '203.0.113.10')
  const bob = await newPlayer(browser, '203.0.113.20')

  await Promise.all([findSession(alice), findSession(bob)])
  await Promise.all([waitForRound(alice), waitForRound(bob)])

  // Two messages each, both ways: the early guess needs them (D11).
  await send(alice, 'hey there')
  await expect(partnerMessages(bob)).toHaveText(['hey there'])
  await send(bob, 'hi, how is it going')
  await expect(partnerMessages(alice)).toHaveText(['hi, how is it going'])
  await send(alice, 'pretty good, you?')
  await send(bob, 'not bad at all')
  await expect(partnerMessages(alice)).toHaveCount(2)
  await expect(partnerMessages(bob)).toHaveCount(2)

  // Alice guesses early; Bob is told and keeps his own clock (D2).
  await guessEarly(alice)
  await expect(bob.getByText('Your partner is ready to guess. You can keep chatting.')).toBeVisible()
  await vote(alice, 'Human')
  await expectReveal(alice, 'a human.')
  await expect(alice.getByText('You guessed human. Right.')).toBeVisible()

  await guessEarly(bob)
  await vote(bob, 'AI')
  await expectReveal(bob, 'a human.')
  await expect(bob.getByText('You guessed AI. Wrong.')).toBeVisible()

  // Play again starts a new search.
  await alice.getByRole('button', { name: 'Play again' }).click()
  await expect(alice.getByRole('button', { name: 'Cancel' })).toBeVisible()
  await alice.getByRole('button', { name: 'Cancel' }).click()
})
