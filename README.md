# go-devsecops-gateway
### Disposable API checks
The gateway accepts HTTP/1 and cleartext HTTP/2 on the private lab network.
GET /health returns 200. GET /catalog returns a book (200). POST /orders
accepts application/json `{"sku":"book","quantity":2}` and returns total 240
(201). Both business routes require a short-lived lab Bearer JWT (401 if
missing). CI routes all five cases through an isolated passive ZAP daemon.
No public listener or persistent order database is involved.
