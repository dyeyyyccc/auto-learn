// Package lesson is the daily lesson's path: seven units, each with the shape
// of answer it teaches and the questions it asks.
//
// The web app shows these same units from packages/shared. This copy is held
// to that one by a test against contract/shared.json; edit the TypeScript
// first, re-record, then bring this file into line.
package lesson

// Prompt is one question a unit can ask.
type Prompt struct {
	ID   string `json:"id"`
	Text string `json:"text"`
}

// Unit is one step of the path.
type Unit struct {
	ID    int    `json:"id"`
	Title string `json:"title"`
	// What the learner is practising, in one line.
	Goal string `json:"goal"`
	// The parts an answer should have, in order.
	Parts []string `json:"parts"`
	// How long an answer should run.
	TargetSeconds int `json:"targetSeconds"`
	// Zero when the unit has no retry target or no preparation time.
	RetryTargetSeconds int      `json:"retryTargetSeconds,omitempty"`
	PrepSeconds        int      `json:"prepSeconds,omitempty"`
	Prompts            []Prompt `json:"prompts"`
}

// Find returns a unit by its number, which runs from one.
func Find(id int) (Unit, bool) {
	if id < 1 || id > len(Units) {
		return Unit{}, false
	}
	return Units[id-1], true
}

// Prompt returns one of the unit's questions by id.
func (u Unit) Prompt(id string) (Prompt, bool) {
	for _, prompt := range u.Prompts {
		if prompt.ID == id {
			return prompt, true
		}
	}
	return Prompt{}, false
}

// Units is the path, in order.
var Units = []Unit{
	{
		ID:            1,
		Title:         "Point first",
		Goal:          "Say the main point in one sentence before anything else.",
		Parts:         []string{"point"},
		TargetSeconds: 30,
		Prompts: []Prompt{
			{"u1-01", "What is the best thing you have built so far, and why?"},
			{"u1-02", "Which subject at school do you enjoy the most right now?"},
			{"u1-03", "What is one thing you would change about how you study?"},
			{"u1-04", "Where do you get your best work done, at home or somewhere else?"},
			{"u1-05", "What is your favourite way to spend a free weekend?"},
			{"u1-06", "What was the hardest bug you fixed recently?"},
			{"u1-07", "What do you want to do after you graduate?"},
			{"u1-08", "Which app do you open every day, and what makes it good?"},
			{"u1-09", "What is one habit that has helped you the most?"},
			{"u1-10", "What should a first-year student in your course know?"},
			{"u1-11", "What is your go-to meal when you are in a hurry?"},
			{"u1-12", "How do you usually get to school or work, and is it a good way?"},
		},
	},
	{
		ID:            2,
		Title:         "Point, reason, example",
		Goal:          "Back your point with one reason and one real example.",
		Parts:         []string{"point", "reason", "example"},
		TargetSeconds: 45,
		Prompts: []Prompt{
			{"u2-01", "Should students learn to code before college? Give your view."},
			{"u2-02", "Do you prefer working alone or in a team on a project?"},
			{"u2-03", "Is it worth paying for a tool you use every day?"},
			{"u2-04", "Are group projects at school fair to everyone in the group?"},
			{"u2-05", "Is a side project more useful than a class project?"},
			{"u2-06", "What is the most useful thing you learned this year?"},
			{"u2-07", "Is it better to reply to messages right away or in batches?"},
			{"u2-08", "Is it better to learn one programming language well or several a little?"},
			{"u2-09", "Is it okay for a student to use AI help on school work?"},
			{"u2-10", "Do you prefer online classes or classes in person?"},
			{"u2-11", "Is it better to rent near school or to commute from home?"},
			{"u2-12", "Is a good internship more important than good grades?"},
		},
	},
	{
		ID:                 3,
		Title:              "Say it shorter",
		Goal:               "Say the same answer in a minute, then again in twenty seconds.",
		Parts:              []string{"point"},
		TargetSeconds:      60,
		RetryTargetSeconds: 20,
		Prompts: []Prompt{
			{"u3-01", "Tell me about your last project: what it does and why you made it."},
			{"u3-02", "Describe a typical day for you as a student."},
			{"u3-03", "Describe where you live and what it is like."},
			{"u3-04", "Explain what you are studying and why you chose it."},
			{"u3-05", "Tell me about a class you found difficult."},
			{"u3-06", "Describe your favourite place to study."},
			{"u3-07", "Tell me about someone who has influenced your career plans."},
			{"u3-08", "Describe how you prepare for an exam."},
			{"u3-09", "Tell me about the tools you use to code every day."},
			{"u3-10", "Describe a project you worked on with other people."},
			{"u3-11", "Tell me about your plans for the next year."},
			{"u3-12", "Describe the best meal you had this month."},
		},
	},
	{
		ID:            4,
		Title:         "Explain it simply",
		Goal:          "Explain something you know to someone who does not.",
		Parts:         []string{"what it is", "why it matters", "an everyday comparison"},
		TargetSeconds: 60,
		Prompts: []Prompt{
			{"u4-01", "Explain what an API is to someone who does not code."},
			{"u4-02", "Explain what a database is to your lola."},
			{"u4-03", "Explain what Git does to a classmate from another course."},
			{"u4-04", "Explain what a bug is to a ten-year-old."},
			{"u4-05", "Explain what a server is to your parents."},
			{"u4-06", "Explain what an AI chatbot is to a relative who has never used one."},
			{"u4-07", "Explain what an operating system is to a friend who only uses a phone."},
			{"u4-08", "Explain what a computer science student actually does to relatives at a family gathering."},
			{"u4-09", "Explain what cloud storage is to someone who keeps everything on a flash drive."},
			{"u4-10", "Explain what encryption is to a classmate who studies business."},
			{"u4-11", "Explain how GCash works to someone who has only ever paid in cash."},
			{"u4-12", "Explain what a password manager is and why you use one."},
		},
	},
	{
		ID:            5,
		Title:         "Tell a story",
		Goal:          "Tell a short story: the situation, what you did, what happened.",
		Parts:         []string{"situation", "what you did", "what happened"},
		TargetSeconds: 60,
		Prompts: []Prompt{
			{"u5-01", "Tell me about a time a project went wrong and what you did about it."},
			{"u5-02", "Tell me about a time you had to learn something quickly."},
			{"u5-03", "Tell me about a time you helped a classmate or a friend."},
			{"u5-04", "Tell me about a time you nearly missed a deadline."},
			{"u5-05", "Tell me about a time you disagreed with a teammate."},
			{"u5-06", "Tell me about a time you were proud of something you made."},
			{"u5-07", "Tell me about a time something went wrong while you were travelling."},
			{"u5-08", "Tell me about a time you had to speak in front of people."},
			{"u5-09", "Tell me about a time you made a mistake at school or at work."},
			{"u5-10", "Tell me about a time the power or internet went out at a bad moment."},
			{"u5-11", "Tell me about a time you tried something for the first time."},
			{"u5-12", "Tell me about a time you asked for help and got it."},
		},
	},
	{
		ID:            6,
		Title:         "Think on your feet",
		Goal:          "Answer a question you did not expect, after five seconds to think.",
		Parts:         []string{"point", "reason"},
		TargetSeconds: 30,
		PrepSeconds:   5,
		Prompts: []Prompt{
			{"u6-01", "If you could keep only one app on your phone, which would it be?"},
			{"u6-02", "Would you rather have a quiet weekend or a busy one?"},
			{"u6-03", "What is the most overrated thing in tech right now?"},
			{"u6-04", "Would you rather work from home or in an office?"},
			{"u6-05", "What is one rule you would add to your school?"},
			{"u6-06", "If you had a free day tomorrow, what would you do first?"},
			{"u6-07", "Rice or bread for breakfast?"},
			{"u6-08", "When you start a project, which matters more, speed or quality?"},
			{"u6-09", "Would you rather be a very good coder or a very good speaker?"},
			{"u6-10", "What is one thing every student should own?"},
			{"u6-11", "Is it better to wake up early or stay up late?"},
			{"u6-12", "What would you do with an extra hour every day?"},
		},
	},
	{
		ID:            7,
		Title:         "Short talk",
		Goal:          "Give a two-minute talk with an opening line and a closing line.",
		Parts:         []string{"opening line", "point", "closing line"},
		TargetSeconds: 120,
		Prompts: []Prompt{
			{"u7-01", "Give a short talk on why you chose to study computer science."},
			{"u7-02", "Give a short talk on what your biggest project taught you."},
			{"u7-03", "Give a short talk on how a student can use their time better."},
			{"u7-04", "Give a short talk on the best advice you have ever received."},
			{"u7-05", "Give a short talk on what you want your first job to be like."},
			{"u7-06", "Give a short talk on why students should build things outside of class."},
			{"u7-07", "Give a short talk on what makes a good teammate."},
			{"u7-08", "Give a short talk on how you handle stress around exams and deadlines."},
			{"u7-09", "Give a short talk on your hometown and what a visitor should know."},
			{"u7-10", "Give a short talk recommending one tool or habit to other students."},
			{"u7-11", "Give a short talk on what you hope to be doing in five years."},
			{"u7-12", "Give a short talk on the hardest thing you learned and how you got through it."},
		},
	},
}
