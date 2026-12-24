package editor

// announceMessage emits MessageShown once for each new message.
func (e *Editor) announceMessage() {
	if e.msg == "" || e.msg == e.lastLogged || e.askKey != nil {
		if e.msg == "" {
			e.lastLogged = ""
		}
		return
	}
	e.lastLogged = e.msg
	e.emit(MessageShown{e.msg})
}
