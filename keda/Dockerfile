FROM alpine:3.18

# Install CA certificates for HTTPS connections
RUN apk --no-cache add ca-certificates tzdata

# Set work directory
WORKDIR /app

# Copy the binary
COPY keda-mcp-server .

# Make it executable
RUN chmod +x keda-mcp-server

# Create non-root user
RUN adduser -D -s /bin/sh keda-user
USER keda-user

# Expose port
EXPOSE 3333 9443

# Run the binary
ENTRYPOINT ["./keda-mcp-server"]