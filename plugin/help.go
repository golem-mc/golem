package plugin

// HelpMap is the table of topics /help answers.
type HelpMap interface {
	// Topic answers the topic of this name, ignoring case.
	Topic(name string) (HelpTopic, bool)
	// Topics lists every topic except the index.
	Topics() []HelpTopic
	// Add adds a topic, replacing the one of its name.
	Add(t HelpTopic)
}

// HelpTopic is one page of /help.
type HelpTopic interface {
	Name() string
	// ShortText is the line the index shows.
	ShortText() string
	// FullText is what /help <name> pages through, with § colour codes.
	FullText(sender CommandSender) string
	// CanSee tells whether sender is shown the topic.
	CanSee(sender CommandSender) bool
}

// NewHelpTopic answers a topic of fixed text, visible to senders with permission.
func NewHelpTopic(name, shortText, fullText, permission string) HelpTopic {
	return customHelpTopic{name, shortText, shortText + "\n" + fullText, permission}
}

type customHelpTopic struct{ name, short, full, permission string }

func (t customHelpTopic) Name() string                         { return t.name }
func (t customHelpTopic) ShortText() string                    { return t.short }
func (t customHelpTopic) FullText(sender CommandSender) string { return t.full }
func (t customHelpTopic) CanSee(sender CommandSender) bool {
	return t.permission == "" || sender.HasPermission(t.permission)
}
