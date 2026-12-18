package modelpick

// PreferredFree orders the hosted provider's free models. It applies only
// when every candidate of the fallback is a free model of the hosted
// provider, so a new free launch does not take over the default by release
// date alone. It is Bellu data and stays empty until the hosted catalog
// lists free models.
var PreferredFree = []string{}
