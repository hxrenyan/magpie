package provider

// RemoteLibraryPath is where a remote magpie tells its Library's prompts
// and skills (KoiLx0 on X: managed on one computer, not on every client).
// It is answered to the computer itself and to a full-access gateway key
// of a magpie shared on the local network, as the quotas are.
const RemoteLibraryPath = "/v1/magpie/library"
