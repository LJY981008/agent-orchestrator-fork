package controllers

// LADO fork: DTOs of the workspace asset folder list (issues #22, #137).

// LadoWorkspaceAssetsResponse lists the non-repository folders a new session
// of the project gets.
type LadoWorkspaceAssetsResponse struct {
	ProjectID string                             `json:"projectId" description:"The project."`
	Applies   bool                               `json:"applies" description:"False for a project that is not a workspace: asset folders are copied into workspace sessions only, and folders is empty."`
	Folders   []LadoWorkspaceAssetFolderResponse `json:"folders" description:"The folders by path, always an array. A workspace with registered folders lists those; one without lists the top-level non-repository folders its root repository ignores, leaving out folders named in symlinks and common build output names."`
}

// LadoWorkspaceAssetFolderResponse is one folder of the list.
type LadoWorkspaceAssetFolderResponse struct {
	Path     string `json:"path" description:"The folder relative to the workspace root, with forward slashes."`
	Source   string `json:"source" enum:"registered,ignored" description:"registered: a folder the workspace registered before AO stopped recording plain folders; it is copied as before. ignored: a top-level folder the root repository ignores; it is copied only when the session branch's .gitignore ignores it too."`
	Excluded bool   `json:"excluded" description:"The workspaceAssets exclude list leaves the whole folder out of the copy."`
}
