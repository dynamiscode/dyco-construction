package catalog

import httpapi "github.com/dynamiscode/dyco-construction/internal/httpapi"

func parseETag(value string) (int64, bool) { return httpapi.ParseETag(value) }
