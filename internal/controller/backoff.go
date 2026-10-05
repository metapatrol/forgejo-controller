package controller

import (
	"math"
	"time"

	ctrl "sigs.k8s.io/controller-runtime"
)

const (
	backoffBase   = 10 * time.Second
	backoffMax    = 10 * time.Minute
	backoffFactor = 2.0
)

// requeueBackoff returns a requeue duration using exponential backoff
// based on the number of consecutive failures (retryCount).
func requeueBackoff(retryCount int) time.Duration {
	if retryCount <= 0 {
		return backoffBase
	}
	d := float64(backoffBase) * math.Pow(backoffFactor, float64(retryCount))
	if d > float64(backoffMax) {
		return backoffMax
	}
	return time.Duration(d)
}

// requeueNow asks for another pass straight away — after a finalizer was
// added, so that the reconcile continues on the object as it is now stored.
// controller-runtime deprecated Result.Requeue in favour of RequeueAfter; a
// millisecond is "now" for that purpose.
var requeueNow = ctrl.Result{RequeueAfter: time.Millisecond}
