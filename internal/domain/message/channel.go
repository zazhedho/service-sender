package message

type Channel string

const ChannelEmail Channel = "email"

var Channels = []Channel{ChannelEmail}

func (c Channel) RoutingKey() string { return "message." + string(c) + ".v1" }

func (c Channel) Queue() string { return "message." + string(c) }
