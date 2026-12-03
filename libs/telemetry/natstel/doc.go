// SPDX-License-Identifier: BSD-3-Clause

// Package natstel provides PrincessPink's NATS and JetStream OpenTelemetry
// trace propagation and consumer span helpers built on
// [telemetry.NATSHeaderCarrier] (ADR-0004).
//
// Use [Inject], [InjectMsg], or [Publish] when publishing domain events or
// outbox messages onto NATS JetStream, and [Extract], [ExtractMsg], or
// [WrapHandler] in durable pull consumers so causal W3C Trace Context and
// Baggage flow end-to-end across asynchronous simulation, statistics, and chat
// pipelines.
package natstel
