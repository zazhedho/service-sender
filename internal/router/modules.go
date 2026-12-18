package router

import (
	routeremail "service-sender/internal/router/email"
	routermessage "service-sender/internal/router/message"
	"service-sender/internal/router/module"
)

var modules = []module.Entry{
	{Name: "email", Register: routeremail.Register},
	{Name: "message", Register: routermessage.Register},
}
