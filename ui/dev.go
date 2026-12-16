package ui

// devBuild reports whether this binary was built by goi run or goi serve, so
// development-only affordances such as the inspector shortcut are available.
var devBuild = isDevBuild()
