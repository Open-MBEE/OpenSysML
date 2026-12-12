//go:build !sysml_lsp_core

package lsp

// customCapabilities is the custom-method vocabulary this build serves.
func customCapabilities() map[string]any {
	return map[string]any{
		"openSysmlRender":            true,
		"openSysmlRenderDocument":    true,
		"openSysmlApplyModelEdit":    true,
		"openSysmlStdlibContent":     true,
		"openSysmlDebug":             true,
		CrossDocumentCapability:      true,
		RenderPaletteCapability:      true,
		RenderFormsCapability:        renderFormNames(),
		RenderStylesCapability:       renderStyleNames(),
		RenderPortsCapability:        renderPortsNames(),
		RenderLinesCapability:        renderLinesNames(),
		RenderCompartmentsCapability: renderCompartmentsNames(),
		RenderRolesCapability:        renderRolesNames(),
		RenderElementsCapability:     renderElementNames(),
		RenderDepthCapability:        true,
		RenderIncludeCapability:      true,
		RenderNodeShapeCapability:    true,
		RelatedElementsCapability:    relatedKindNames(),
		RenderOverlaysCapability:     renderOverlayNames(),
		LayoutCapability:             true,
	}
}
