package correction

import "github.com/tess1o/geopulse/backend-go/internal/web"

type editTargetJSON = web.JSON[*editTarget]
type editEffectsJSON = web.JSON[[]editTarget]
