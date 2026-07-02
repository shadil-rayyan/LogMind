# Distributed Order System

This example models a small retail checkout flow with three services:

- `gateway`: accepts checkout requests and orchestrates the workflow
- `inventory`: reserves stock for the order
- `payment`: authorizes the charge

Each service posts operational logs to LogMind so you can see how a real distributed system shows up in the incident stream.

## Why This Example Exists

A frontend app is useful, but it does not show the failure modes that matter here. Checkout, reservation, and payment are the kinds of calls that break in production, so this example gives you a better mental model for how LogMind behaves under service-to-service traffic.

## Run It

Start LogMind first:

```bash
docker compose up -d
```

Then run the services in three terminals:

```bash
go run ./Doc/examples/distributed-order-system/inventory
go run ./Doc/examples/distributed-order-system/payment
go run ./Doc/examples/distributed-order-system/gateway
```

## Send A Checkout Request

```bash
curl -X POST http://localhost:18080/checkout \
  -H "Content-Type: application/json" \
  -d '{"order_id":"ord_1001","sku":"widget-v1","quantity":2,"amount":149.99}'
```

## Expected Behavior

- `gateway` logs the request, calls inventory, then calls payment
- `inventory` decrements stock when it can reserve the requested SKU
- `payment` approves normal amounts and rejects obviously invalid ones
- LogMind receives the logs from all three services and can surface the error burst if one of them starts failing

## Ports

- LogMind: `http://localhost:8080`
- Gateway: `http://localhost:18080`
- Inventory: `http://localhost:18081`
- Payment: `http://localhost:18082`

## Source Files

- [Gateway](distributed-order-system/gateway/main.go)
- [Inventory](distributed-order-system/inventory/main.go)
- [Payment](distributed-order-system/payment/main.go)
- [Shared LogMind client](distributed-order-system/common/logmind.go)
