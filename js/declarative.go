package js

import "github.com/psilva261/mycel/nodes"

func (js *JS) setHTMLUnsafeNode(n *nodes.Node, val string) {
	if n == nil {
		return
	}
	js.withScriptExecutionSuppressed(func() {
		_ = n.SetInnerHTML(val)
		js.disableScripts(n)
		js.markDirty()
	})
	srs := js.applyDeclarativeShadowRoots(n)
	js.applyPartialUpdates(n)
	for _, sr := range srs {
		js.applyPartialUpdates(sr)
	}
	js.refreshDocumentStyles()
}
