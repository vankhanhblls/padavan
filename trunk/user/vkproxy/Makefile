THISDIR := $(shell pwd)
XRAY_VER := v1.8.24
XRAY_ZIP := Xray-linux-mips32le-$(XRAY_VER).zip
XRAY_URL := https://github.com/XTLS/Xray-core/releases/download/$(XRAY_VER)/Xray-linux-mips32le.zip

all: xray_dl build_ctl

xray_dl:
	@if [ ! -f "$(THISDIR)/xray_softfloat" ]; then \
		echo "Downloading Xray-core $(XRAY_VER) mips32le..."; \
		wget -t5 --timeout=30 --no-check-certificate -O "$(THISDIR)/$(XRAY_ZIP)" "$(XRAY_URL)"; \
		rm -rf "$(THISDIR)/xray_tmp" && mkdir -p "$(THISDIR)/xray_tmp"; \
		unzip -oq "$(THISDIR)/$(XRAY_ZIP)" -d "$(THISDIR)/xray_tmp"; \
		if [ -f "$(THISDIR)/xray_tmp/xray_softfloat" ]; then \
			cp -f "$(THISDIR)/xray_tmp/xray_softfloat" "$(THISDIR)/xray_softfloat"; \
		else \
			echo "ERROR: xray_softfloat not found in $(XRAY_ZIP)!" && exit 1; \
		fi; \
		chmod 755 "$(THISDIR)/xray_softfloat"; \
		rm -rf "$(THISDIR)/xray_tmp"; \
	fi

build_ctl:
	@echo "Building vkproxy-ctl (linux/mipsle softfloat, anti-RE obfuscated)..."
	@if command -v garble >/dev/null 2>&1; then \
		cd "$(THISDIR)/src" && GOOS=linux GOARCH=mipsle GOMIPS=softfloat CGO_ENABLED=0 garble -literals -tiny -seed=random build -trimpath -ldflags="-s -w" -o "$(THISDIR)/vkproxy-ctl" . ; \
	else \
		cd "$(THISDIR)/src" && GOOS=linux GOARCH=mipsle GOMIPS=softfloat CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o "$(THISDIR)/vkproxy-ctl" . ; \
	fi
	chmod 755 "$(THISDIR)/vkproxy-ctl"

clean:
	rm -f "$(THISDIR)/vkproxy-ctl"

romfs:
	mkdir -p $(ROMFSDIR)/usr/bin
	cp -f "$(THISDIR)/xray_softfloat" $(ROMFSDIR)/usr/bin/xray
	cp -f "$(THISDIR)/vkproxy-ctl" $(ROMFSDIR)/usr/bin/vkproxy-ctl
	chmod 755 $(ROMFSDIR)/usr/bin/xray $(ROMFSDIR)/usr/bin/vkproxy-ctl
