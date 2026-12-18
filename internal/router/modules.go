package router

import (
	routermessage "service-sender/internal/router/message"
	"service-sender/internal/router/module"
)

var modules = []module.Entry{{Name: "message", Register: routermessage.Register}}
