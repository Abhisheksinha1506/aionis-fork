package server

import (
	"errors"
	"io"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"

	"github.com/aionis-ai/aionis/internal/billing"
	"github.com/aionis-ai/aionis/internal/config"
)

func stripeWebhookHandler(as *AppState) gin.HandlerFunc {
	return func(c *gin.Context) {
		if as.Billing == nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "Billing store unavailable"})
			return
		}

		payload, err := io.ReadAll(io.LimitReader(c.Request.Body, 1<<20))
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Failed to read webhook body"})
			return
		}

		secret := config.Billing().StripeWebhookSecret
		if err := billing.VerifyStripeSignature(payload, c.GetHeader("Stripe-Signature"), secret, time.Now(), billing.DefaultStripeTolerance); err != nil {
			c.JSON(http.StatusUnauthorized, gin.H{"error": err.Error()})
			return
		}

		event, err := billing.ParseStripeWebhook(payload)
		if errors.Is(err, billing.ErrIgnoredEvent) {
			// Stripe retries every response that is not a success, so acknowledge the event.
			c.JSON(http.StatusOK, gin.H{"received": true, "ignored": true})
			return
		}
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}

		duplicate, err := as.Billing.HandleSubscriptionEvent(c.Request.Context(), event)
		if err != nil {
			as.Logger.Error("Failed to process Stripe webhook", zap.String("event_id", event.EventID), zap.Error(err))
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to process subscription event"})
			return
		}

		c.JSON(http.StatusOK, gin.H{
			"received":  true,
			"duplicate": duplicate,
			"event_id":  event.EventID,
			"plan_tier": event.PlanTier,
		})
	}
}

func razorpayWebhookHandler(as *AppState) gin.HandlerFunc {
	return func(c *gin.Context) {
		if as.Billing == nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "Billing store unavailable"})
			return
		}

		payload, err := io.ReadAll(io.LimitReader(c.Request.Body, 1<<20))
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Failed to read webhook body"})
			return
		}

		secret := config.Billing().RazorpayWebhookSecret
		if err := billing.VerifyRazorpaySignature(payload, c.GetHeader("X-Razorpay-Signature"), secret); err != nil {
			c.JSON(http.StatusUnauthorized, gin.H{"error": err.Error()})
			return
		}

		event, err := billing.ParseRazorpayWebhook(payload, c.GetHeader("X-Razorpay-Event-Id"))
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}

		duplicate, err := as.Billing.HandleSubscriptionEvent(c.Request.Context(), event)
		if err != nil {
			as.Logger.Error("Failed to process Razorpay webhook", zap.String("event_id", event.EventID), zap.Error(err))
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to process subscription event"})
			return
		}

		c.JSON(http.StatusOK, gin.H{
			"received":  true,
			"duplicate": duplicate,
			"event_id":  event.EventID,
			"plan_tier": event.PlanTier,
		})
	}
}

func getBillingHandler(as *AppState) gin.HandlerFunc {
	return func(c *gin.Context) {
		if as.Billing == nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "Billing store unavailable"})
			return
		}

		orgIDVal, _ := c.Get(ginContextOrgIDKey)
		orgID, _ := orgIDVal.(string)
		if orgID == "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Organization context missing"})
			return
		}

		info, err := as.Billing.GetOrgBilling(c.Request.Context(), orgID)
		if err != nil {
			c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
			return
		}

		bCfg := config.Billing()
		c.JSON(http.StatusOK, gin.H{
			"org_id":                  info.OrgID,
			"plan_tier":               info.PlanTier,
			"billing_provider":        info.BillingProvider,
			"billing_status":          info.BillingStatus,
			"billing_customer_id":     info.BillingCustomerID,
			"billing_subscription_id": info.BillingSubscriptionID,
			"current_period_end":      info.CurrentPeriodEnd,
			"checkout_url":            bCfg.CheckoutURL,
			"portal_url":              bCfg.PortalURL,
		})
	}
}
