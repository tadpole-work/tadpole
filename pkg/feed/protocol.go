package feed

const (
	KeyPrefix        = "tp_live_"
	Version          = 1
	MinClientVersion = "0.1.0"
	SchemaHeader     = "X-Tadpole-Feed"
	SchemaVersion    = "2"
)

var LegacyATS = []string{"greenhouse", "lever", "ashby", "workday"}

type Header struct {
	V         int    `json:"v"`
	Kind      string `json:"kind"`
	From      int64  `json:"from"`
	To        int64  `json:"to"`
	More      bool   `json:"more"`
	MinClient string `json:"minClient"`
}

type EmbedResponse struct {
	Model  string `json:"model"`
	Vector []byte `json:"vector"`
}
