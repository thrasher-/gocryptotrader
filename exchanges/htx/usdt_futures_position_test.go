package htx

import (
	"context"
	"net/http"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thrasher-corp/gocryptotrader/common"
	"github.com/thrasher-corp/gocryptotrader/currency"
	"github.com/thrasher-corp/gocryptotrader/encoding/json"
	"github.com/thrasher-corp/gocryptotrader/exchanges/asset"
	"github.com/thrasher-corp/gocryptotrader/exchanges/order"
	"github.com/thrasher-corp/gocryptotrader/exchanges/request"
	"github.com/thrasher-corp/gocryptotrader/types"
)

func TestGetV5OpenPositions(t *testing.T) {
	t.Parallel()
	skipLiveWithoutCredentials(t)
	code := btcusdtPair
	if mockTests {
		code = ethusdtPair
	}
	result, err := e.GetV5OpenPositions(t.Context(), code)
	require.NoError(t, err, "GetV5OpenPositions must not error")
	if mockTests {
		exp := []V5OpenPositionResponse{
			{
				ContractCode:      "ETH-USDT",
				PositionSide:      "both",
				Direction:         "buy",
				OpenAveragePrice:  types.Number(1672.36),
				MarginMode:        "cross",
				Volume:            types.Number(10),
				Available:         types.Number(10),
				LeverageRate:      5,
				LiquidationPrice:  types.Number(-6615323.171692131),
				InitialMargin:     types.Number(23.9516),
				MaintenanceMargin: types.Number(0.4490925),
				Margin:            types.Number(0.9132650120173271),
				ProfitUnreal:      types.Number(-47.478),
				ProfitRate:        types.Number(-1.9822),
				MarginRate:        types.Number(0.000000681298594547),
				MarginCurrency:    currency.USDT,
				MarkPrice:         types.Number(1197.58),
				ContractType:      "swap",
				CreatedTime:       types.Time(time.UnixMilli(1740451087505)),
				UpdatedTime:       types.Time(time.UnixMilli(1740451087505)),
			},
		}
		assert.Equal(t, exp, result, "GetV5OpenPositions should decode the positions")
		return
	}
	for i := range result {
		assert.Equalf(t, "BTC-USDT", result[i].ContractCode, "GetV5OpenPositions should return position %d of the requested contract", i)
		assert.Containsf(t, []string{"cross", "isolated"}, result[i].MarginMode, "GetV5OpenPositions should return position %d's margin mode", i)
	}
}

func TestGetV5Leverage(t *testing.T) {
	t.Parallel()
	skipLiveWithoutCredentials(t)
	positionSide := "long"
	if !mockTests {
		positionSide = ""
	}
	result, err := e.GetV5Leverage(t.Context(), btcusdtPair, "cross", positionSide)
	require.NoError(t, err, "GetV5Leverage must not error")
	if mockTests {
		exp := []V5LeverageResponse{
			{
				ContractCode: "BTC-USDT",
				ContractType: "swap",
				MarginMode:   "cross",
				PositionSide: "long",
				LeverageRate: 5,
				AvailableLeverage: []uint64{
					3,
					4,
					5,
					6,
					7,
				},
			},
		}
		assert.Equal(t, exp, result, "GetV5Leverage should decode the leverage")
		return
	}
	require.NotEmpty(t, result, "GetV5Leverage must return the contract's leverage")
	for i := range result {
		assert.Equalf(t, "BTC-USDT", result[i].ContractCode, "GetV5Leverage should return leverage %d of the requested contract", i)
		assert.Positivef(t, result[i].LeverageRate, "GetV5Leverage should return leverage %d's rate", i)
	}
}

func TestSetV5Leverage(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		req  *V5SetLeverageRequest
		err  error
	}{
		{name: "nil request", err: common.ErrNilPointer},
		{name: "no contract code", req: &V5SetLeverageRequest{MarginMode: "cross", LeverageRate: 5}, err: currency.ErrCurrencyPairEmpty},
		{name: "no margin mode", req: &V5SetLeverageRequest{ContractCode: "BTC-USDT", LeverageRate: 5}, err: errMarginModeUnset},
		{name: "no leverage", req: &V5SetLeverageRequest{ContractCode: "BTC-USDT", MarginMode: "cross"}, err: errInvalidLeverage},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := e.SetV5Leverage(t.Context(), tc.req)
			require.ErrorIs(t, err, tc.err, "SetV5Leverage must reject an invalid request")
		})
	}
	t.Run("documented reply", func(t *testing.T) {
		t.Parallel()
		skipLiveUnlessCanManipulate(t)
		req := &V5SetLeverageRequest{ContractCode: "BTC-USDT", MarginMode: "cross", PositionSide: "long", LeverageRate: 5}
		if !mockTests {
			req.PositionSide = ""
		}
		result, err := e.SetV5Leverage(t.Context(), req)
		require.NoError(t, err, "SetV5Leverage must not error")
		require.NotNil(t, result, "SetV5Leverage must return the leverage set")
		if mockTests {
			exp := &V5SetLeverageResponse{ContractCode: "BTC-USDT", MarginMode: "cross", PositionSide: "long", LeverageRate: 5}
			assert.Equal(t, exp, result, "SetV5Leverage should decode the leverage set")
			return
		}
		assert.Equal(t, types.Number(5), result.LeverageRate, "SetV5Leverage should set the requested leverage")
	})
}

func TestGetV5PositionMode(t *testing.T) {
	t.Parallel()
	skipLiveWithoutCredentials(t)
	result, err := e.GetV5PositionMode(t.Context())
	require.NoError(t, err, "GetV5PositionMode must not error")
	require.NotNil(t, result, "GetV5PositionMode must return the position mode")
	if mockTests {
		exp := &V5PositionModeResponse{PositionMode: "dual_side"}
		assert.Equal(t, exp, result, "GetV5PositionMode should decode the position mode")
		return
	}
	assert.Contains(t, []string{"single_side", "dual_side"}, result.PositionMode, "GetV5PositionMode should return a documented position mode")
}

func TestSetV5PositionMode(t *testing.T) {
	t.Parallel()
	t.Run("no position mode", func(t *testing.T) {
		t.Parallel()
		_, err := e.SetV5PositionMode(t.Context(), "")
		require.ErrorIs(t, err, errInvalidPositionMode, "SetV5PositionMode must require a position mode")
	})
	t.Run("documented reply", func(t *testing.T) {
		t.Parallel()
		skipLiveUnlessCanManipulate(t)
		// A mode change holds the exchange's position mode guard, which another test's submissions on e must not meet
		ex := newTestExchange(t)
		if !mockTests {
			_, err := ex.SetV5PositionMode(t.Context(), "invalid")
			require.ErrorIs(t, err, request.ErrAuthRequestFailed, "HTX must refuse an undocumented position mode")
			return
		}
		result, err := ex.SetV5PositionMode(t.Context(), "dual_side")
		require.NoError(t, err, "SetV5PositionMode must not error")
		exp := &V5PositionModeResponse{PositionMode: "dual_side"}
		assert.Equal(t, exp, result, "SetV5PositionMode should decode the position mode set")
		assert.Zero(t, ex.positionModeState.Load(), "SetV5PositionMode should release the guard")
	})
	t.Run("exclude overlapping submissions and mode changes", func(t *testing.T) {
		t.Parallel()
		started, release := make(chan struct{}), make(chan struct{})
		var calls atomic.Int32
		h := newTestServerExchange(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			assert.Equal(t, "/v5/position/mode", r.URL.Path, "only the mode change should reach the server")
			if calls.Add(1) == 1 {
				close(started)
				<-release
			}
			_, err := w.Write([]byte(`{"code":200,"data":{"position_mode":"single_side"}}`))
			assert.NoError(t, err, "Write should not error")
		}))
		// Registered after the server's cleanup, so a failed assertion cannot strand its handler
		var releaseOnce sync.Once
		t.Cleanup(func() { releaseOnce.Do(func() { close(release) }) })
		h.Websocket.SetCanUseAuthenticatedEndpoints(true)
		result := make(chan error, 1)
		go func() { _, err := h.SetV5PositionMode(t.Context(), "single_side"); result <- err }()
		select {
		case <-started:
		case err := <-result:
			require.FailNowf(t, "the mode change must reach the server", "SetV5PositionMode returned before reaching HTX: %v", err)
		case <-time.After(5 * time.Second):
			require.FailNow(t, "the mode change must reach the server")
		}
		submission := &order.Submit{Exchange: h.Name, Pair: btcusdtPair, AssetType: asset.USDTMarginedFutures, Side: order.Buy, Type: order.Limit, Price: 100, Amount: 1}
		_, err := h.SubmitOrder(t.Context(), submission)
		require.ErrorIs(t, err, errPositionModeInUse, "REST submission must not race a mode change")
		assert.Equal(t, int64(positionModeChanging), h.positionModeState.Load(), "refused REST submission should preserve the mode change reservation")
		_, err = h.WebsocketSubmitOrder(t.Context(), submission)
		require.ErrorIs(t, err, errPositionModeInUse, "websocket submission must not race a mode change")
		assert.Equal(t, int64(positionModeChanging), h.positionModeState.Load(), "refused websocket submission should preserve the mode change reservation")
		_, err = h.WebsocketSubmitOrders(t.Context(), []*order.Submit{submission})
		require.ErrorIs(t, err, errPositionModeInUse, "batch submission must not race a mode change")
		assert.Equal(t, int64(positionModeChanging), h.positionModeState.Load(), "refused batch submission should preserve the mode change reservation")
		_, err = h.SetV5PositionMode(t.Context(), "dual_side")
		require.ErrorIs(t, err, errPositionModeInUse, "mode changes must exclude each other")
		assert.Equal(t, int64(positionModeChanging), h.positionModeState.Load(), "refused mode change should preserve the existing reservation")
		releaseOnce.Do(func() { close(release) })
		select {
		case err := <-result:
			require.NoError(t, err, "initial mode change must complete")
		case <-time.After(5 * time.Second):
			require.FailNow(t, "initial mode change must complete")
		}
		assert.Zero(t, h.positionModeState.Load(), "successful mode change should release the guard")
		_, err = h.SetV5PositionMode(t.Context(), "dual_side")
		require.NoError(t, err, "later mode changes must remain usable")
	})
	t.Run("release after failure", func(t *testing.T) {
		t.Parallel()
		h := newTestServerExchange(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, err := w.Write([]byte(`{"code":400,"message":"rejected"}`))
			assert.NoError(t, err, "Write should not error")
		}))
		_, err := h.SetV5PositionMode(t.Context(), "dual_side")
		require.ErrorIs(t, err, request.ErrAuthRequestFailed, "rejected mode change must fail")
		assert.Zero(t, h.positionModeState.Load(), "failed mode change should release the guard")
	})
}

func TestAcquirePositionModeForSubmission(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name         string
		initialState int64
		cancelled    bool
		wantErr      error
		wantState    int64
	}{
		{name: "idle", wantState: 1},
		{name: "existing submissions", initialState: 2, wantState: 3},
		{name: "cancelled", cancelled: true, wantErr: context.Canceled},
		{name: "cancelled with existing submissions", initialState: 2, cancelled: true, wantErr: context.Canceled, wantState: 2},
		{name: "mode change busy", initialState: positionModeChanging, wantErr: errPositionModeInUse, wantState: positionModeChanging},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			h := new(Exchange)
			h.positionModeState.Store(tc.initialState)
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			if tc.cancelled {
				cancel()
			}
			err := h.acquirePositionModeForSubmission(ctx)
			if tc.wantErr != nil {
				require.ErrorIs(t, err, tc.wantErr, "acquisition must return the expected error")
			} else {
				require.NoError(t, err, "submission must acquire the mode guard")
			}
			assert.Equal(t, tc.wantState, h.positionModeState.Load(), "acquisition should preserve existing ownership")
			if err == nil {
				assert.Equal(t, tc.initialState, h.positionModeState.Add(-1), "release should remove only this submission")
			}
		})
	}
	t.Run("simultaneous submissions", func(t *testing.T) {
		t.Parallel()
		const submissions = 32
		h := new(Exchange)
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		start := make(chan struct{})
		acquired := make(chan error, submissions)
		for range submissions {
			go func() {
				<-start
				acquired <- h.acquirePositionModeForSubmission(ctx)
			}()
		}
		close(start)
		for range submissions {
			select {
			case err := <-acquired:
				require.NoError(t, err, "each simultaneous submission must acquire the guard")
			case <-ctx.Done():
				require.FailNow(t, "simultaneous submissions must acquire before the deadline")
			}
		}
		assert.Equal(t, int64(submissions), h.positionModeState.Load(), "each active submission should be counted")
		assert.False(t, h.positionModeState.CompareAndSwap(0, positionModeChanging), "active submissions should exclude a mode change")
		for range submissions {
			h.positionModeState.Add(-1)
		}
		assert.Zero(t, h.positionModeState.Load(), "releasing every submission should restore idle state")
	})
	t.Run("submission competing with mode change", func(t *testing.T) {
		t.Parallel()
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		for range 100 {
			h := new(Exchange)
			start := make(chan struct{})
			submission := make(chan error, 1)
			modeChange := make(chan bool, 1)
			go func() {
				<-start
				submission <- h.acquirePositionModeForSubmission(ctx)
			}()
			go func() {
				<-start
				modeChange <- h.positionModeState.CompareAndSwap(0, positionModeChanging)
			}()
			close(start)
			var submissionErr error
			select {
			case submissionErr = <-submission:
			case <-ctx.Done():
				require.FailNow(t, "competing submission must complete before the deadline")
			}
			var modeChanged bool
			select {
			case modeChanged = <-modeChange:
			case <-ctx.Done():
				require.FailNow(t, "competing mode change must complete before the deadline")
			}
			if modeChanged {
				require.ErrorIs(t, submissionErr, errPositionModeInUse, "submission must reject an acquired mode change")
				assert.Equal(t, int64(positionModeChanging), h.positionModeState.Load(), "rejected submission should preserve mode change ownership")
				h.positionModeState.Store(0)
			} else {
				require.NoError(t, submissionErr, "submission must exclude the competing mode change")
				assert.Equal(t, int64(1), h.positionModeState.Load(), "mode change should preserve submission ownership")
				h.positionModeState.Add(-1)
			}
			assert.Zero(t, h.positionModeState.Load(), "releasing the winning operation should restore idle state")
		}
	})
}

func TestGetV5PositionRiskLimit(t *testing.T) {
	t.Parallel()
	skipLiveWithoutCredentials(t)
	positionSide := "short"
	if !mockTests {
		positionSide = ""
	}
	result, err := e.GetV5PositionRiskLimit(t.Context(), btcusdtPair, "cross", positionSide)
	require.NoError(t, err, "GetV5PositionRiskLimit must not error")
	if mockTests {
		exp := []V5PositionRiskLimitResponse{
			{
				ContractCode:          "BTC-USDT",
				MarginMode:            "cross",
				PositionSide:          "short",
				MaximumLeverage:       types.Number(200),
				MaintenanceMarginRate: types.Number(0.00385),
				MaximumVolume:         types.Number(400),
				MinimumVolume:         types.Number(1),
				VolumeUnit:            "usdt",
			},
		}
		assert.Equal(t, exp, result, "GetV5PositionRiskLimit should decode the risk limits")
		return
	}
	for i := range result {
		assert.Equalf(t, "BTC-USDT", result[i].ContractCode, "GetV5PositionRiskLimit should return risk limit %d of the requested contract", i)
	}
}

func TestGetV5PositionRiskLimitTiers(t *testing.T) {
	t.Parallel()
	t.Run("no contract code", func(t *testing.T) {
		t.Parallel()
		_, err := e.GetV5PositionRiskLimitTiers(t.Context(), currency.EMPTYPAIR, "cross")
		require.ErrorIs(t, err, currency.ErrCurrencyPairEmpty, "GetV5PositionRiskLimitTiers must require a contract code")
	})
	t.Run("documented reply", func(t *testing.T) {
		t.Parallel()
		skipLiveWithoutCredentials(t)
		marginMode := ""
		if !mockTests {
			marginMode = "cross"
		}
		result, err := e.GetV5PositionRiskLimitTiers(t.Context(), btcusdtPair, marginMode)
		require.NoError(t, err, "GetV5PositionRiskLimitTiers must not error")
		if mockTests {
			exp := []V5PositionRiskLimitTierResponse{
				{
					ContractCode:          "BTC-USDT",
					MarginMode:            "cross",
					Tier:                  1,
					MaximumLeverage:       types.Number(200),
					MaintenanceMarginRate: types.Number(0.0028),
					MaximumVolume:         types.Number(400000),
					VolumeUnit:            "usdt",
				},
				{
					ContractCode:          "BTC-USDT",
					MarginMode:            "cross",
					Tier:                  2,
					MaximumLeverage:       types.Number(175),
					MaintenanceMarginRate: types.Number(0.003),
					MaximumVolume:         types.Number(450000),
					MinimumVolume:         types.Number(400000),
					VolumeUnit:            "usdt",
				},
				{
					ContractCode:          "BTC-USDT",
					MarginMode:            "cross",
					Tier:                  3,
					MaximumLeverage:       types.Number(150),
					MaintenanceMarginRate: types.Number(0.0035),
					MaximumVolume:         types.Number(500000),
					MinimumVolume:         types.Number(450000),
					VolumeUnit:            "usdt",
				},
				{
					ContractCode:          "BTC-USDT",
					MarginMode:            "cross",
					Tier:                  4,
					MaximumLeverage:       types.Number(125),
					MaintenanceMarginRate: types.Number(0.004),
					MaximumVolume:         types.Number(600000),
					MinimumVolume:         types.Number(500000),
					VolumeUnit:            "usdt",
				},
				{
					ContractCode:          "BTC-USDT",
					MarginMode:            "cross",
					Tier:                  5,
					MaximumLeverage:       types.Number(100),
					MaintenanceMarginRate: types.Number(0.0055),
					MaximumVolume:         types.Number(3600000),
					MinimumVolume:         types.Number(600000),
					VolumeUnit:            "usdt",
				},
			}
			assert.Equal(t, exp, result, "GetV5PositionRiskLimitTiers should decode the tiers")
			return
		}
		require.NotEmpty(t, result, "GetV5PositionRiskLimitTiers must return the contract's tiers")
		assert.Equal(t, uint64(1), result[0].Tier, "GetV5PositionRiskLimitTiers should return the first tier first")
	})
}

func TestAdjustV5PositionMargin(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		req  *V5AdjustPositionMarginRequest
		err  error
	}{
		{name: "nil request", err: common.ErrNilPointer},
		{name: "no contract code", req: &V5AdjustPositionMarginRequest{PositionSide: "long", Type: "add", Amount: 10}, err: currency.ErrCurrencyPairEmpty},
		{name: "no position side", req: &V5AdjustPositionMarginRequest{ContractCode: "BTC-USDT", Type: "add", Amount: 10}, err: errPositionSideUnset},
		{name: "no adjustment type", req: &V5AdjustPositionMarginRequest{ContractCode: "BTC-USDT", PositionSide: "long", Amount: 10}, err: errInvalidRequestType},
		{name: "no amount", req: &V5AdjustPositionMarginRequest{ContractCode: "BTC-USDT", PositionSide: "long", Type: "add"}, err: errInvalidTransferAmount},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			err := e.AdjustV5PositionMargin(t.Context(), tc.req)
			require.ErrorIs(t, err, tc.err, "AdjustV5PositionMargin must reject an invalid request")
		})
	}
	t.Run("documented reply", func(t *testing.T) {
		t.Parallel()
		skipLiveUnlessCanManipulate(t)
		if !mockTests {
			err := e.AdjustV5PositionMargin(t.Context(), &V5AdjustPositionMarginRequest{ContractCode: "INVALID-USDT", PositionSide: "long", Type: "add", Amount: 1})
			require.ErrorIs(t, err, request.ErrAuthRequestFailed, "HTX must refuse a margin change in an unknown contract")
			return
		}
		err := e.AdjustV5PositionMargin(t.Context(), &V5AdjustPositionMarginRequest{ContractCode: "BTC-USDT", PositionSide: "long", Type: "add", Amount: 10})
		require.NoError(t, err, "AdjustV5PositionMargin must not error")
	})
}

func TestSwitchLinearSwapLeverage(t *testing.T) {
	t.Parallel()
	t.Run("documented replies", func(t *testing.T) {
		t.Parallel()
		skipLiveUnlessCanManipulate(t)
		err := e.SwitchLinearSwapLeverage(t.Context(), btcusdtPair, 5, true, order.Buy)
		require.NoError(t, err, "SwitchLinearSwapLeverage must not error")
	})
	t.Run("no contract code", func(t *testing.T) {
		t.Parallel()
		err := e.SwitchLinearSwapLeverage(t.Context(), currency.EMPTYPAIR, 5, true, order.Buy)
		require.ErrorIs(t, err, currency.ErrCurrencyPairEmpty, "SwitchLinearSwapLeverage must require a contract code")
	})
	for _, tc := range []struct {
		name         string
		mode         string
		crossMargin  bool
		side         order.Side
		wantSide     string
		wantErr      error
		modeResponse string
	}{
		{name: "one-way isolated buy", mode: "single_side", side: order.Buy, wantSide: "both"},
		{name: "one-way isolated sell", mode: "single_side", side: order.Sell, wantSide: "both"},
		{name: "one-way cross buy", mode: "single_side", crossMargin: true, side: order.Buy, wantSide: "both"},
		{name: "one-way cross sell", mode: "single_side", crossMargin: true, side: order.Sell, wantSide: "both"},
		{name: "one-way unspecified isolated side", mode: "single_side", wantSide: "both"},
		{name: "one-way unspecified cross side", mode: "single_side", crossMargin: true, wantSide: "both"},
		{name: "hedge isolated buy", mode: "dual_side", side: order.Buy, wantSide: "long"},
		{name: "hedge isolated sell", mode: "dual_side", side: order.Sell, wantSide: "short"},
		{name: "hedge cross buy", mode: "dual_side", crossMargin: true, side: order.Buy, wantSide: "long"},
		{name: "hedge cross sell", mode: "dual_side", crossMargin: true, side: order.Sell, wantSide: "short"},
		{name: "hedge long", mode: "dual_side", side: order.Long, wantSide: "long"},
		{name: "hedge short", mode: "dual_side", side: order.Short, wantSide: "short"},
		{name: "hedge unspecified cross side", mode: "dual_side", crossMargin: true},
		{name: "hedge unspecified isolated side", mode: "dual_side", wantErr: order.ErrSideIsInvalid},
		{name: "invalid side", mode: "single_side", side: order.AnySide, wantErr: order.ErrSideIsInvalid},
		{name: "mode request failure", modeResponse: `{"code":400,"message":"mode unavailable"}`, wantErr: request.ErrAuthRequestFailed},
		{name: "null mode response", modeResponse: `null`, wantErr: errExpectedResponseBody},
		{name: "unsupported mode", mode: "unsupported", wantErr: errInvalidPositionMode},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var calls atomic.Int32
			h := newTestServerExchange(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/v5/position/mode" {
					assert.Equal(t, http.MethodGet, r.Method, "the position mode should be queried")
					reply := tc.modeResponse
					if reply == "" {
						reply = `{"code":200,"data":{"position_mode":"` + tc.mode + `"}}`
					}
					_, err := w.Write([]byte(reply))
					assert.NoError(t, err, "Write should not error")
					return
				}
				calls.Add(1)
				assert.Equal(t, "/v5/position/lever", r.URL.Path, "the leverage should be set")
				assert.Equal(t, http.MethodPost, r.Method, "the leverage should be set with POST")
				var body V5SetLeverageRequest
				if assert.NoError(t, json.NewDecoder(r.Body).Decode(&body), "the leverage body should decode") {
					marginMode := "isolated"
					if tc.crossMargin {
						marginMode = "cross"
					}
					assert.Equal(t, V5SetLeverageRequest{ContractCode: "BTC-USDT", MarginMode: marginMode, PositionSide: tc.wantSide, LeverageRate: 5}, body, "the leverage change should target the account's position mode")
				}
				_, err := w.Write([]byte(`{"code":200,"data":{}}`))
				assert.NoError(t, err, "Write should not error")
			}))
			err := h.SwitchLinearSwapLeverage(t.Context(), btcusdtPair, 5, tc.crossMargin, tc.side)
			if tc.wantErr != nil {
				require.ErrorIs(t, err, tc.wantErr, "SwitchLinearSwapLeverage must return the expected error")
				assert.Zero(t, calls.Load(), "a failed validation or mode lookup should prevent a leverage change")
				return
			}
			require.NoError(t, err, "SwitchLinearSwapLeverage must not error")
			assert.Equal(t, int32(1), calls.Load(), "exactly one leverage change should be sent")
		})
	}
}
