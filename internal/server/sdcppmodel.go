package server

import (
	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

// sd-server's native async routes (/sdcpp/v1/img_gen, /sdcpp/v1/vid_gen) read a
// body `model` as a per-request model SELECTION object ({"recipe":...,
// "models":{...}}) from master ~1150 on, and reject anything else with 400
// `invalid_model_config: expected an object`. Our `model` is the routing id: it
// picked the process, and that process was launched with the right model on its
// command line, so sd-server must not see it. Older builds ignored the key, so
// dropping it is safe for every version.
//
// Only a string is dropped. An object is a caller deliberately using sd-server's
// own selection API and is passed through, though it would never have routed
// here in the first place.
func dropSDCppRoutingModel(body []byte) ([]byte, error) {
	if gjson.GetBytes(body, "model").Type != gjson.String {
		return body, nil
	}
	return sjson.DeleteBytes(body, "model")
}
