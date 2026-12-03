FROM --platform=linux/amd64 alpine:3.5
RUN apk add --no-cache openssh bash && ssh-keygen -A && adduser -D -s /bin/bash tester && echo 'tester:x' | chpasswd
COPY ca.pub /etc/ssh/ca.pub
RUN printf 'TrustedUserCAKeys /etc/ssh/ca.pub\nPasswordAuthentication no\nUsePAM no\n' >> /etc/ssh/sshd_config
CMD ["/usr/sbin/sshd","-D","-e"]
