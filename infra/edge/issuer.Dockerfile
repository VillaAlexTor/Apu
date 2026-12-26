FROM alpine:3.24
RUN apk add --no-cache openssl
COPY issue.sh /issue.sh
ENTRYPOINT ["sh", "/issue.sh"]
