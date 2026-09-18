package console

// NewModel lets the external tests build the console's model the way Run does,
// without exporting it from the production build. Tests drive it through
// tea.Model alone and never see the concrete type.
var NewModel = newModel
