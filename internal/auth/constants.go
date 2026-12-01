package auth

const (
	// Количество случайных байт до кодирования в HEX.
	TokenSize = 32

	DefaultTokenHashDir = "token_hashes"
	TokenHashExtension  = ".sha256"
	CrawlerIDPattern    = `^crawler-[0-9]{3}$`

	tokenHexLength   = 2 * TokenSize
	authorizationKey = "authorization"
	bearerPrefix     = "Bearer "
)
