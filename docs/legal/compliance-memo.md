# Compliance memo: UK OSA, EU DSA, EU AI Act, provider policies, countries (DRAFT)

> **Not legal advice.** Written by an AI agent on 2026-12-13 from public sources (linked at each point) and the
> product docs. It is a map of questions for a lawyer, not answers. `GUESS:` marks the agent's own inference.
> Operator name, country and size are unknown, and several conclusions depend on them.

## 1. Bottom line

| Area | Likely applies? | Effort for HUMAI | Biggest risk |
|---|---|---|---|
| UK Online Safety Act | Yes, if UK players are allowed | Medium–high | A tick box doesn't count as age assurance, so Ofcom will likely treat the game as **likely to be accessed by children**, and stranger chat is a grooming risk factor. |
| EU Digital Services Act | Yes, light-touch | Low | Mostly paperwork: contact point, terms content, and an EU legal representative if the operator is outside the EU. |
| EU AI Act Art. 50(1) | Yes, since 2 Aug 2026 | Low (copy), but one open legal question | The bot **denies being an AI** when asked. |
| GDPR / UK GDPR | Yes | Low | The privacy notice must match what hosting and CDN actually log. |
| Anthropic usage policy | Yes | Risk accepted (owner keeps denial) | “Bots that claim to be human” is a listed example of a prohibited use. |
| OpenRouter / DeepInfra / Fireworks terms | Yes | Low | Generic “no deceptive purpose / impersonation” clauses. |

**Owner decisions (Osama, 2026-12-14):**
1. **The bot keeps denying being an AI when asked.** Osama relies on the up-front disclosure in the terms, the landing
   line, the checkbox and the chat header that a partner may be an AI that says it's human. Policy risk noted in §4.
2. The UK is geoblocked at launch, so the OSA duties below don't apply for now. §2.
3. Block the countries in §6: the UK, Australia, sanctioned places, China/Hong Kong/Macau, and anywhere the AI
   providers don't serve.
4. The privacy notice names AI providers by category, not fixed names, and hosting logs keep no IPs (OPS-04).

Also decided: chat is English only, and messages in non-Latin scripts can't be sent (a send filter, backend task).
Still open: name the operator and fill the placeholders.

## 2. UK Online Safety Act

HUMAI is a **user-to-user service** (players send each other content). The Act reaches non-UK services that have a
significant number of UK users or target the UK. Duties for every in-scope service, however small
([Ofcom: illegal content duties](https://www.ofcom.org.uk/online-safety/illegal-and-harmful-content/illegal-content-duties-under-the-online-safety-act)):

- **Illegal content risk assessment** covering 18 kinds of priority illegal content, **grooming** included, done
  **within three months of launching**, written down, and redone before any significant change. Ofcom recommends a
  yearly review.
- **Measures**: follow Ofcom's Codes of Practice (or record alternatives); remove illegal content swiftly once aware;
  an easy way to report it; a complaints procedure; terms of service that explain all this (the draft terms §4–§5 try
  to); a named person accountable for online safety.
- A **low-risk** service (low or negligible risk for all 18 kinds) gets the minimum set of measures.

**Children.** Every in-scope service must do a **children's access assessment**. Ofcom says self-declaration of age
is **not** capable of being highly effective, and that “most Part 3 services that do not use highly effective age
assurance are likely to be accessed by children”
([Ofcom: age assurance](https://www.ofcom.org.uk/online-safety/protecting-children/age-assurance)). If so, HUMAI also
needs a **children's risk assessment** (within three months of launch) and protections for children
([Ofcom: protection of children duties](https://www.ofcom.org.uk/online-safety/protecting-children/protection-of-children-duties-under-the-online-safety-act)).

> GUESS: anonymous one-to-one chat with strangers, no accounts and no age check is close to the textbook grooming risk
> profile. With an 18+ tick box only, an honest risk assessment probably can't rate grooming “low”. That pushes HUMAI
> toward the medium/high-risk measures, which are hard to meet without accounts.

**Coming next.** The Government laid regulations on 8 Dec 2026 to raise the minimum age for *certain social media
services* to 16 with highly effective age checks, intended to start 26 May 2027, subject to Parliament
([Ofcom](https://www.ofcom.org.uk/online-safety/protecting-children/raising-the-age-for-children-to-access-social-media-ofcom-sets-out-practical-industry-guidance-on-age-checks-at-16)).
GUESS: HUMAI is probably not on the indicative list, but it must self-assess once the rules pass.

**Decided: option 1, geoblock the UK at launch.** The options were:
1. **Geoblock the UK at launch** (cheapest; revisit with launch data). Note the IP-based block must use the trusted
   client IP (plan §5.2), and VPN users will still get through; that's generally accepted as reasonable steps.
2. **Add highly effective age assurance for UK players** (a third-party age-estimation provider before
   `find_session`), then do both risk assessments. Costs money per check and adds friction to a two-minute game.
3. Launch with the tick box and the risk assessments, accepting the risk. Not recommended.

> GUESS: CSAM. If a reported chat contains child sexual abuse material, UK and US law have reporting duties for some
> providers (NCA in the UK, NCMEC in the US for US providers). P-03 should write down what the reviewer does.

## 3. EU: Digital Services Act and AI Act

**DSA.** HUMAI is an intermediary service. Recital 14 says interpersonal communication between “a finite number of
persons” falls outside the definition of an *online platform*
([DSA recital 14](https://prighter.com/resources/laws/dsa/recitals/recital-14)).

> GUESS: a one-to-one chat that disappears after two minutes is probably interpersonal communication, so HUMAI is
> probably **not an online platform**. It is at most a hosting service (and maybe only a “mere conduit”). Either way,
> the platform duties in Section 3 (complaints system, Art. 28 minors' protection, etc.) don't apply to micro and
> small enterprises anyway, except Art. 24(3)
> ([CRC Bulgaria](https://crc.bg/en/rubrics/826/exclusion-of-micro-and-small-enterprises)).

What likely does apply ([ANCOM summary](https://ancom.ro/en/furnizori-servicii-intermediare_7085)):

- **Art. 11–12**: a single point of contact for authorities and one for users, electronic and user-friendly
  (the terms §11 name it).
- **Art. 13**: an **EU legal representative** if the operator isn't established in the EU but offers the service there.
- **Art. 14**: terms that describe content restrictions, moderation tools (including automated ones), human review
  and the complaints process (terms §3–§5).
- **Art. 15** annual transparency report: micro and small enterprises are exempt.
- If HUMAI counts as hosting: **Art. 16** notice-and-action (the email route in terms §4), **Art. 17** statement of
  reasons to a restricted user (hard with anonymous players; GUESS it applies only where contact details are known),
  **Art. 18** notifying authorities of suspected crimes threatening life or safety.

**AI Act Art. 50(1)** applies from 2 August 2026: an AI system that interacts directly with people must be designed so
they are told it's an AI, specifically and at the point of interaction. The Commission's guidelines read the “obvious
from the circumstances” exception narrowly (“almost no doubt left”), say a notice buried in terms isn't enough, and,
per DLA Piper's summary, say: “If someone asks the machine if it is a machine, it must answer honestly”
([DLA Piper, Aug 2026](https://www.dlapiper.com/en-ar/insights/publications/2026/08/the-eus-new-guidelines-on-ai-transparency)).

> GUESS: HUMAI's case for compliance is that the possibility of AI is disclosed before and during every round, the
> player opted into a game about exactly this, and the answer is revealed at the end
> ([ai-disclosure.md](ai-disclosure.md)). The honest-answer line cuts against a bot that says “lol no”. A bot that
> deflects (“thats what youre supposed to figure out”) is better but still doesn't answer honestly mid-round. No
> source found addresses a consensual Turing-test game. **This is the main question for the lawyer.** Fines for
> Art. 50 breaches go up to €15m or 3% of turnover, but enforcement against a small, transparent game seems unlikely.

**GDPR.** The privacy notice covers the basics. Also: keep a short record of processing; consider a brief DPIA (new
technology, chats with strangers, possible sensitive content in reports); sign each AI provider's data processing
terms.

## 4. AI provider usage policies

| Provider | What the policy says | Read for HUMAI |
|---|---|---|
| **Anthropic** ([Usage Policy](https://www.anthropic.com/aup), effective 8 Dec 2026) | Prohibits fake personas meant “to convince people they are interacting with a human when they are not”, but not clearly disclosed parody, satire or fiction. Lists “bots that claim to be human” under deceptive campaigns. Consumer chatbots must “disclose to users that they are interacting with AI rather than a human”, at the start of each session or in the product interface. | **Medium risk as built.** The disclosed game is a reasonable fit for the fiction carve-out, but an outright “lol no” to “are you a bot?” is the listed example. |
| **OpenRouter** ([Terms](https://openrouter.ai/terms), updated 31 Aug 2026) | No impersonating “any person or entity” or misrepresenting identity. Using a model means accepting that model's terms; we answer for our end users. Account holder must be 18+. | Low risk: the persona is not a real person. The upstream terms (DeepInfra/Fireworks, model licence) still apply. |
| **DeepInfra** ([Terms](https://deepinfra.com/terms), modified 15 Oct 2026) | No use “for any illegal, fraudulent, or deceptive purpose, to impersonate any person or entity”. | Low–medium: a consented, disclosed game is not a fraudulent purpose, but “deceptive” is broad. |
| **Fireworks** ([Terms](https://fireworks.ai/terms-of-service)) | Not verified: the terms PDF couldn't be fetched from here. A third-party summary showed no bot-disclosure clause. | **Owner should read it.** |
| **DeepSeek V4.1 Flash** (model licence) | GUESS: V4 was released under the MIT licence ([news](https://www.kucoin.com/news/flash/deepseek-v4-open-source-model-launches-with-1-6t-parameters-and-mit-license)); MIT has no use restrictions. V4.1 Flash's licence not checked. | Check the model card. |

**Decided (Osama, 2026-12-14): keep denying**, relying on the up-front disclosure ([ai-disclosure.md](ai-disclosure.md)).
Risk accepted: Anthropic's policy text and the Art. 50 guidance above cut against it; the disclosure, consent and
reveal are the mitigation. The agent's alternative, not adopted: a `partner.v3.md` that never claims to be human and never confesses: deflect, joke or turn the
question around (“are YOU”, “thats literally the game”, “guess at the end lol”). v2 already lists two of these; it's
mainly dropping “lol no”. This is a product decision (it may lower the fooled rate), so it's the owner's call, then a
BE-10-style prompt task with evals. Optionally, ask Anthropic for written confirmation that the game fits its policy.

## 5. Not covered here

US state chatbot-disclosure laws (for example California's), consumer law on the free service, Jordan or other
home-country law of the operator, accessibility law, and tax/company setup. GUESS: none of these change the launch
plan, but a lawyer in the operator's country should glance at them.

## 6. Countries to block at launch (decided 2026-12-14)

All rows below are accepted. Re-check the sanctions and supported-country lists before launch.

| Block | Reason | Confidence |
|---|---|---|
| **United Kingdom** (unless option 2 in §2) | OSA children's duties with no real age check; grooming risk. | Medium. Cheapest way to avoid the biggest open duty. |
| **Australia** | Under-16 social media minimum age (fines up to ~A$49.5m) covers services whose significant purpose is online social interaction; online games are excluded only when gaming is the sole or primary purpose ([eSafety FAQ](https://www.esafety.gov.au/about-us/industry-regulation/social-media-age-restrictions/faqs)). GUESS: a game that *is* chatting with strangers could be argued either way. | Medium. |
| **Iran, North Korea, Cuba, Syria, Russia, Belarus, and the occupied Crimea, Donetsk and Luhansk regions** | Sanctions: our AI providers are US companies, and serving these places is risky for them and us. | GUESS: check the current US/EU/UK lists and each provider's supported-country list. |
| **China, Hong Kong, Macau** | Not in Anthropic's supported regions (GUESS, check the current list), and China requires licences for public chat and generative AI services. | Medium. |
| **Anywhere else outside the AI providers' supported-country lists** | Using the API to serve users there may breach provider terms. | Check Anthropic's and OpenRouter's lists. |

Keep the EU open: the DSA load is light. The block needs a GeoIP lookup on the trusted client IP at connection time,
before `find_session`, and an honest “not available in your country” screen. That's a small BE + FE task
(not in the backlog yet).

> GUESS: Middle East countries are likely a large share of players (plan §0.3: Ithaca's users). None is on the list,
> but some have broad cybercrime and content laws; if the operator is based in one, local advice matters more than
> anything above.
