// SPDX-License-Identifier: MIT

package sessionserver_test

import (
	"github.com/lennylabs/lenny/pkg/gateway/core/session/sessionserver"
	"github.com/lennylabs/lenny/pkg/uploadtoken/uploadtokentest"
)

// withDigest returns req with a fresh §7.1 upload token digest when it
// carries none, so a test that is not about the upload token creates as a
// client does.
func withDigest(req sessionserver.CreateSessionRequest) sessionserver.CreateSessionRequest {
	if req.UploadTokenDigest == "" {
		_, req.UploadTokenDigest = uploadtokentest.NewSecret()
	}
	return req
}
