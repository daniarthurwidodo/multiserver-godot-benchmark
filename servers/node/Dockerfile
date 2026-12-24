# Build from the repository root: docker build -f servers/node/Dockerfile -t mpbench-node-server .
FROM node:26-slim AS test
WORKDIR /repo/servers/node
COPY servers/node/package.json servers/node/package-lock.json ./
RUN npm ci
COPY protocol/constants.json /repo/protocol/constants.json
COPY protocol/vectors/packets.json /repo/protocol/vectors/packets.json
COPY servers/node/ ./
RUN npm test && touch /unit-tests-passed

FROM node:26-slim
ENV NODE_ENV=production
WORKDIR /app
COPY --from=test /unit-tests-passed /unit-tests-passed
COPY --from=test /repo/servers/node/node_modules ./node_modules
COPY servers/node/package.json ./
COPY servers/node/src ./src
COPY servers/node/cmd ./cmd
ENTRYPOINT ["node", "cmd/server.js"]
