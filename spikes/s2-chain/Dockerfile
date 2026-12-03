FROM alpine:3.22
RUN apk add --no-cache openssh openssh-sftp-server bash iproute2 && ssh-keygen -A && adduser -D -s /bin/bash tester && echo 'tester:spikepass' | chpasswd && passwd -u tester >/dev/null 2>&1 || true
COPY sshd_extra.conf /etc/ssh/sshd_config.d/extra.conf
COPY keys/user1.pub /tmp/user1.pub
COPY keys/ca.pub /etc/ssh/ca.pub
RUN mkdir -p /home/tester/.ssh && chown tester /home/tester/.ssh && chmod 700 /home/tester/.ssh
ARG MODE=key
RUN if [ "$MODE" = key ]; then cp /tmp/user1.pub /home/tester/.ssh/authorized_keys && chown tester /home/tester/.ssh/authorized_keys && chmod 600 /home/tester/.ssh/authorized_keys; fi
RUN if [ "$MODE" = cert ]; then echo 'TrustedUserCAKeys /etc/ssh/ca.pub' >> /etc/ssh/sshd_config.d/extra.conf; fi
RUN if [ "$MODE" = pass ]; then sed -i 's/^PasswordAuthentication no/PasswordAuthentication yes/' /etc/ssh/sshd_config.d/extra.conf; fi
EXPOSE 22
CMD ["/usr/sbin/sshd","-D","-e","-o","LogLevel=DEBUG1"]
