// Package routes holds the Route_Screens of the Bellu terminal UI that are not
// part of the base set (Home, Session and the named pages): Stats, Diff_Viewer,
// gallery and not found. A screen registers a factory under its page id; Install
// adds every registered screen to an app.Registry as a page, so
// store.Route{Kind: store.RoutePage, Page: id} shows it.
package routes
