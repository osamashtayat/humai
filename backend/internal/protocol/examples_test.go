package protocol

// One example of every event, used by the contract tests. Add one here when you add an event.

func ptr[T any](v T) *T { return &v }

func clientExamples() []ClientEvent {
	return []ClientEvent{
		FindSession{AgeConfirmed: true},
		CancelSearch{},
		ClientChatMessage{ClientMsgID: "c-1", Text: "hey, where are you from?"},
		Typing{State: TypingStart},
		RequestVote{},
		SubmitGuess{Guess: GuessAI},
		Resume{Token: "rt_9f2c1b7a"},
		Report{Reason: ReasonHarassment},
	}
}

func serverExamples() []ServerEvent {
	return []ServerEvent{
		Searching{},
		MatchFound{RoundID: "r-1", ServerNow: 1765600000000, EndsAt: 1765600120000,
			EarliestGuessAt: 1765600020000, ResumeToken: "rt_9f2c1b7a"},
		ServerChatMessage{ID: "m-7", From: FromPartner, Text: "lol <3 & stuff", At: 1765600005000},
		MessageAck{ClientMsgID: "c-1", ID: "m-8", At: 1765600006000},
		MessageRejected{ClientMsgID: "c-2", Code: ErrChatTooFast},
		PartnerTyping{State: TypingStop},
		PartnerDeciding{},
		ReportAck{},
		TimerSync{ServerNow: 1765600030000, EndsAt: 1765600120000},
		RoundEnd{Reason: EndEarlyGuess, VoteEndsAt: 1765600140000},
		RevealResult{Partner: PartnerAI, YourGuess: ptr(GuessHuman), Correct: ptr(false),
			Stats: RevealStats{GlobalAccuracy: ptr(0.61)}},
		ErrorEvent{Code: ErrServerBusy, RetryAfterSec: 30},
	}
}

func statsExample() Stats {
	return Stats{
		Rounds:            1200,
		ScoredRounds:      1100,
		Accuracy:          ptr(0.58),
		AccuracyByPartner: PartnerAccuracy{Human: ptr(0.66), AI: ptr(0.5)},
		AIShare:           ptr(0.49),
		FooledRate: []FooledRate{
			{ModelID: "deepseek-v4.1-flash", PromptVersion: "partner.v2", N: 300, Rate: 0.52},
		},
		UpdatedAt: 1765600000000,
	}
}
