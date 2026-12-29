package access

type Mode string

const (
	ModePublic      Mode = "public"
	ModePrivate     Mode = "private"
	ModePrivateAll  Mode = "private_all"
	ModeSSOVerified Mode = "sso_verified"
)

var modes = memberSet[Mode]{ModePublic, ModePrivate, ModePrivateAll, ModeSSOVerified}

func (m Mode) Valid() bool { return modes.valid(m) }

func (m Mode) String() string { return string(m) }

func (Mode) Values() []string { return modes.strings() }

type SubjectType string

const (
	SubjectTypeAccount SubjectType = "account"
	SubjectTypeGroup   SubjectType = "group"
)

var subjectTypes = memberSet[SubjectType]{SubjectTypeAccount, SubjectTypeGroup}

func (t SubjectType) Valid() bool { return subjectTypes.valid(t) }

func (t SubjectType) String() string { return string(t) }

func (SubjectType) Values() []string { return subjectTypes.strings() }
