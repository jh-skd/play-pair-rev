FROM node:24-alpine@sha256:06d7adf3e0ef61a13f1d28682726366f97a15aa1888c934d3ecec86c33918b53
WORKDIR /app
COPY server.mjs journey-routes.mjs guangzhou-journey-routes.json guangzhou-apm-network.json ./
COPY ui ./ui
USER node
EXPOSE 8080
HEALTHCHECK --interval=10s --timeout=3s --retries=3 CMD wget -q -T 2 -O /dev/null http://127.0.0.1:8080/ready
CMD ["node", "server.mjs"]
