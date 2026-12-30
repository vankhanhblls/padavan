<!DOCTYPE html>
<html>
<head>
<title><#Web_Title#> - VPN / Proxy Pro</title>
<meta http-equiv="Content-Type" content="text/html; charset=utf-8">
<meta http-equiv="Pragma" content="no-cache">
<meta http-equiv="Expires" content="-1">

<link rel="shortcut icon" href="images/favicon.ico">
<link rel="icon" href="images/favicon.png">
<link rel="stylesheet" type="text/css" href="/bootstrap/css/bootstrap.min.css">
<link rel="stylesheet" type="text/css" href="/bootstrap/css/main.css">

<script type="text/javascript" src="/jquery.js"></script>
<script type="text/javascript" src="/bootstrap/js/bootstrap.min.js"></script>
<script type="text/javascript" src="/state.js"></script>
<script type="text/javascript" src="/general.js"></script>
<script type="text/javascript" src="/popup.js"></script>

<style>
.vk-tabs { margin-bottom: 12px; }
.vk-badge { display: inline-block; padding: 2px 6px; border-radius: 3px; font-size: 11px; font-weight: bold; color: #fff; }
.vk-ok { background: #2e8b57; }
.vk-fail { background: #c0392b; }
.vk-wait { background: #7f8c8d; }
.vk-proto { background: #2980b9; text-transform: uppercase; }
.vk-dot { display: inline-block; width: 8px; height: 8px; border-radius: 50%; margin-right: 4px; }
.vk-dot-on { background: #27ae60; }
.vk-dot-off { background: #95a5a6; }
.vk-card { background: #f9fafb; border: 1px solid #ddd; border-radius: 4px; padding: 10px 12px; margin-bottom: 12px; }
.vk-table th, .vk-table td { vertical-align: middle !important; font-size: 12px; padding: 6px 6px !important; }
.vk-select { width: 100%; max-width: 220px; margin-bottom: 0 !important; font-size: 12px; height: 26px; padding: 2px 4px; }
.vk-mode { width: 115px; margin-bottom: 0 !important; font-size: 12px; height: 26px; padding: 2px 4px; }
.vk-toast { display:none; padding: 8px 12px; border-radius: 4px; margin-bottom: 10px; font-weight: bold; }
.vk-toast-ok { background: #dff0d8; color: #3c763d; border: 1px solid #d6e9c6; }
.vk-toast-err { background: #f2dede; color: #a94442; border: 1px solid #ebccd1; }
.vk-log { width: 98%; height: 210px; font-family: monospace; font-size: 11px; background: #1e1e1e; color: #d4d4d4; padding: 8px; }
.vk-chk-col { text-align: center !important; white-space: nowrap; }
.vk-small { font-size: 11px; color: #666; }
</style>

<script>
var $j = jQuery.noConflict();
var vkData = null;
var pollTimer = null;

function initial() {
	show_banner(0);
	show_menu(8, -1, 0);
	show_footer();
	loadState();
}

function showToast(msg, isErr) {
	var el = $j('#vk_toast');
	el.removeClass('vk-toast-ok vk-toast-err').addClass(isErr ? 'vk-toast-err' : 'vk-toast-ok');
	el.text(msg).stop(true, true).fadeIn(150);
	clearTimeout(window._vkToastT);
	window._vkToastT = setTimeout(function(){ el.fadeOut(400); }, 5000);
}

function apiCall(payload, cb) {
	$j.ajax({
		url: '/vkproxy.cgi',
		type: 'POST',
		contentType: 'application/json; charset=utf-8',
		data: JSON.stringify(payload),
		dataType: 'json',
		timeout: 36000,
		success: function(res) {
			if (cb) cb(res);
		},
		error: function(xhr, status) {
			if (cb) cb({ ok: false, error: 'Lỗi kết nối API (' + status + ')' });
		}
	});
}

function switchTab(id, btn) {
	$j('.vk-pane').hide();
	$j('#pane_' + id).show();
	$j('#vk_nav li').removeClass('active');
	$j(btn).parent().addClass('active');
	if (id === 'logs') loadLogs();
}

function escHtml(s) {
	if (!s) return '';
	return String(s).replace(/&/g,'&amp;').replace(/</g,'&lt;').replace(/>/g,'&gt;').replace(/"/g,'&quot;');
}

function loadState(silent) {
	apiCall({ action: 'state' }, function(res) {
		if (!res || !res.ok) {
			if (!silent) showToast((res && res.error) ? res.error : 'Không tải được trạng thái VKProxy', true);
			return;
		}
		vkData = res;
		renderAll();
		if (res.checking) {
			$j('#vk_check_status').text('Đang kiểm tra: ' + res.check_prog + ' / ' + res.check_total + ' node...').show();
			clearTimeout(pollTimer);
			pollTimer = setTimeout(function(){ loadState(true); }, 2000);
		} else {
			$j('#vk_check_status').hide();
		}
	});
}

function renderAll() {
	if (!vkData) return;
	var cfg = vkData.config || {};
	var nodes = cfg.nodes || [];
	var subs = cfg.subscriptions || [];
	var devs = vkData.devices || [];

	var okCnt = 0, proxiedDevs = 0;
	for (var i = 0; i < nodes.length; i++) if (nodes[i].status === 'ok') okCnt++;
	for (var j = 0; j < devs.length; j++) if (devs[j].mode === 'proxy') proxiedDevs++;

	$j('#st_xray').html(vkData.xray_running
		? '<span class="vk-badge vk-ok">ĐANG CHẠY</span>'
		: '<span class="vk-badge vk-fail">ĐÃ DỪNG</span>');
	$j('#st_nodes').text(okCnt + ' sống / ' + nodes.length + ' tổng');
	$j('#st_devs').text(proxiedDevs + ' đang qua Proxy / ' + devs.length + ' thiết bị');
	$j('#st_time').text(vkData.router_time || '');

	$j('#g_enabled').prop('checked', !!cfg.enabled);
	$j('#g_webrtc').prop('checked', !!cfg.global_block_webrtc);
	$j('#g_apiso').prop('checked', !!cfg.global_ap_isolation);
	$j('#g_def_mode').val(cfg.default_mode || 'direct');

	var defOpts = '<option value="">-- Chọn Proxy mặc định --</option>';
	for (var i = 0; i < nodes.length; i++) {
		var n = nodes[i];
		var lbl = '[' + n.protocol.toUpperCase() + '] ' + n.name;
		if (n.status === 'ok') lbl += ' (' + n.latency_ms + 'ms - ' + (n.exit_ip || '') + ')';
		defOpts += '<option value="' + escHtml(n.id) + '">' + escHtml(lbl) + '</option>';
	}
	$j('#g_def_node').html(defOpts).val(cfg.default_node_id || '');
	$j('#g_def_node').toggle((cfg.default_mode || 'direct') === 'proxy');

	renderDevices(devs, nodes);
	renderNodes(nodes);
	renderSubs(subs);
}

function renderDevices(devs, nodes) {
	var tbody = $j('#tbl_devices tbody');
	tbody.empty();
	if (!devs.length) {
		tbody.append('<tr><td colspan="9" style="text-align:center;color:#777;">Chưa phát hiện thiết bị nào trong LAN.</td></tr>');
		return;
	}
	for (var i = 0; i < devs.length; i++) {
		var d = devs[i];
		var macId = d.mac.replace(/:/g, '');
		var dot = d.online ? '<span class="vk-dot vk-dot-on" title="Đang kết nối"></span>' : '<span class="vk-dot vk-dot-off" title="Ngoại tuyến"></span>';

		var nodeOpts = '<option value="">-- Chọn VPN / Proxy --</option>';
		for (var k = 0; k < nodes.length; k++) {
			var n = nodes[k];
			var tag = '[' + n.protocol.toUpperCase() + '] ' + n.name;
			if (n.status === 'ok') tag += ' (' + n.latency_ms + 'ms | ' + (n.country || n.exit_ip) + ')';
			else if (n.status === 'fail') tag += ' [LỖI]';
			var sel = (d.node_id === n.id) ? ' selected' : '';
			nodeOpts += '<option value="' + escHtml(n.id) + '"' + sel + '>' + escHtml(tag) + '</option>';
		}

		var tr = '<tr id="dev_row_' + macId + '">' +
			'<td>' + dot + '<b>' + escHtml(d.hostname) + '</b><div class="vk-small">' + escHtml(d.ip || '-') + ' | ' + escHtml(d.mac) + '</div></td>' +
			'<td><select class="vk-mode" id="dm_' + macId + '" onchange="onDevModeChange(\'' + macId + '\')">' +
				'<option value="direct"' + (d.mode==='direct'?' selected':'') + '>Mạng gốc</option>' +
				'<option value="proxy"' + (d.mode==='proxy'?' selected':'') + '>VPN / Proxy</option>' +
				'<option value="block"' + (d.mode==='block'?' selected':'') + '>Chặn mạng</option>' +
			'</select></td>' +
			'<td><select class="vk-select" id="dn_' + macId + '" ' + (d.mode!=='proxy'?'disabled':'') + '>' + nodeOpts + '</select></td>' +
			'<td class="vk-chk-col"><input type="checkbox" id="dks_' + macId + '" ' + (d.kill_switch?'checked':'') + ' title="Khóa cứng WAN gốc, tuyệt đối không lộ IP khi chuyển hoặc khi proxy chết"></td>' +
			'<td class="vk-chk-col"><input type="checkbox" id="dw_' + macId + '" ' + (d.block_webrtc?'checked':'') + ' title="Chặn STUN/TURN/QUIC/mDNS chống lộ IP thật qua WebRTC"></td>' +
			'<td class="vk-chk-col"><input type="checkbox" id="di_' + macId + '" ' + (d.isolate?'checked':'') + ' title="Cô lập L2/L3, không cho nhìn thấy hay giao tiếp với thiết bị khác trong LAN"></td>' +
			'<td class="vk-chk-col"><input type="checkbox" id="da_' + macId + '" ' + (d.block_admin_ui?'checked':'') + ' title="Chặn thiết bị này truy cập trang quản trị router"></td>' +
			'<td><button type="button" class="btn btn-mini btn-primary" onclick="saveDevice(\'' + escHtml(d.mac) + '\',\'' + escHtml(d.hostname) + '\',\'' + escHtml(d.ip) + '\')">Áp dụng</button></td>' +
		'</tr>';
		tbody.append(tr);
	}
}

function onDevModeChange(macId) {
	var m = $j('#dm_' + macId).val();
	$j('#dn_' + macId).prop('disabled', m !== 'proxy');
	if (m === 'proxy') {
		$j('#dks_' + macId).prop('checked', true);
	}
}

function saveDevice(mac, name, ip) {
	var macId = mac.replace(/:/g, '');
	var mode = $j('#dm_' + macId).val();
	var nodeId = $j('#dn_' + macId).val();
	if (mode === 'proxy' && !nodeId) {
		showToast('Vui lòng chọn 1 node VPN/Proxy cho thiết bị ' + name, true);
		return;
	}
	var payload = {
		action: 'set_device',
		mac: mac,
		name: name,
		last_ip: ip,
		mode: mode,
		node_id: nodeId,
		kill_switch: $j('#dks_' + macId).is(':checked'),
		block_webrtc: $j('#dw_' + macId).is(':checked'),
		isolate: $j('#di_' + macId).is(':checked'),
		block_admin_ui: $j('#da_' + macId).is(':checked')
	};
	showToast('Đang áp dụng nóng cho ' + name + ' (các thiết bị khác giữ nguyên kết nối)...', false);
	apiCall(payload, function(res) {
		if (!res || !res.ok) {
			showToast((res && res.error) ? res.error : 'Áp dụng thất bại', true);
			return;
		}
		showToast('Đã chuyển cấu hình cho ' + name + ' thành công — không ảnh hưởng thiết bị khác!', false);
		loadState(true);
	});
}

function addManualDevice() {
	var mac = $j('#m_mac').val().trim().toUpperCase().replace(/-/g, ':');
	var name = $j('#m_name').val().trim() || ('Thiết bị ' + mac);
	if (!/^([0-9A-F]{2}:){5}[0-9A-F]{2}$/.test(mac)) {
		showToast('Địa chỉ MAC không hợp lệ (ví dụ: AA:BB:CC:11:22:33)', true);
		return;
	}
	apiCall({
		action: 'set_device',
		mac: mac,
		name: name,
		mode: 'direct',
		kill_switch: true,
		block_webrtc: false,
		isolate: false,
		block_admin_ui: false
	}, function(res) {
		if (!res || !res.ok) {
			showToast((res && res.error) ? res.error : 'Không thêm được thiết bị', true);
			return;
		}
		$j('#m_mac').val('');
		$j('#m_name').val('');
		showToast('Đã thêm thiết bị ' + mac, false);
		loadState(true);
	});
}

function saveGlobal() {
	var payload = {
		action: 'set_global',
		enabled: $j('#g_enabled').is(':checked'),
		global_block_webrtc: $j('#g_webrtc').is(':checked'),
		global_ap_isolation: $j('#g_apiso').is(':checked'),
		default_mode: $j('#g_def_mode').val(),
		default_node_id: $j('#g_def_node').val()
	};
	if (payload.default_mode === 'proxy' && !payload.default_node_id) {
		showToast('Vui lòng chọn Proxy mặc định hoặc chuyển chế độ mặc định sang Mạng gốc', true);
		return;
	}
	apiCall(payload, function(res) {
		if (!res || !res.ok) {
			showToast((res && res.error) ? res.error : 'Lưu cấu hình chung lỗi', true);
			return;
		}
		showToast('Đã lưu và áp dụng cấu hình chung thành công!', false);
		loadState(true);
	});
}

function renderNodes(nodes) {
	var q = ($j('#node_filter').val() || '').toLowerCase();
	var tbody = $j('#tbl_nodes tbody');
	tbody.empty();
	var shown = 0;
	for (var i = 0; i < nodes.length; i++) {
		var n = nodes[i];
		var hay = (n.name + ' ' + n.protocol + ' ' + n.host + ':' + n.port + ' ' + (n.exit_ip||'') + ' ' + (n.country||'')).toLowerCase();
		if (q && hay.indexOf(q) < 0) continue;
		shown++;

		var stHtml = '<span class="vk-badge vk-wait">Chưa check</span>';
		if (n.status === 'ok') stHtml = '<span class="vk-badge vk-ok">SỐNG (' + n.latency_ms + ' ms)</span>';
		else if (n.status === 'fail') stHtml = '<span class="vk-badge vk-fail" title="' + escHtml(n.check_err||'') + '">CHẾT</span>';

		var ipInfo = n.exit_ip ? ('<b>' + escHtml(n.exit_ip) + '</b><div class="vk-small">' + escHtml(n.country||'') + (n.isp ? ' - ' + escHtml(n.isp) : '') + '</div>') : '<span class="vk-small">' + escHtml(n.check_err || '-') + '</span>';

		var tr = '<tr>' +
			'<td><b>' + escHtml(n.name) + '</b><div class="vk-small">' + escHtml(n.host + ':' + n.port) + (n.tls && n.tls !== 'none' ? ' [' + escHtml(n.tls.toUpperCase()) + ']' : '') + '</div></td>' +
			'<td><span class="vk-badge vk-proto">' + escHtml(n.protocol) + '</span></td>' +
			'<td>' + stHtml + '</td>' +
			'<td>' + ipInfo + '</td>' +
			'<td style="white-space:nowrap;">' +
				'<button type="button" class="btn btn-mini btn-info" id="chkbtn_' + escHtml(n.id) + '" onclick="checkOneNode(\'' + escHtml(n.id) + '\')">Check</button> ' +
				'<button type="button" class="btn btn-mini btn-danger" onclick="deleteNode(\'' + escHtml(n.id) + '\')">Xóa</button>' +
			'</td>' +
		'</tr>';
		tbody.append(tr);
	}
	if (!shown) {
		tbody.append('<tr><td colspan="5" style="text-align:center;color:#777;">Chưa có node VPN/Proxy nào. Hãy dán danh sách ở khung phía trên hoặc nhập LinkSub!</td></tr>');
	}
}

function importBulkNodes() {
	var text = $j('#bulk_text').val();
	if (!text.trim()) {
		showToast('Vui lòng dán danh sách VMess/VLESS/Trojan/SS/SOCKS5/HTTP vào ô nhập!', true);
		return;
	}
	apiCall({
		action: 'import_nodes',
		text: text,
		default_raw_proto: $j('#bulk_raw_proto').val()
	}, function(res) {
		if (!res || !res.ok) {
			showToast((res && res.error) ? res.error : 'Nhập hàng loạt thất bại', true);
			return;
		}
		$j('#bulk_text').val('');
		showToast('Đã nhập thành công: +' + res.added + ' mới, ' + res.updated + ' cập nhật!', false);
		loadState(true);
	});
}

function checkOneNode(id) {
	var btn = $j('#chkbtn_' + id);
	btn.prop('disabled', true).text('...');
	apiCall({ action: 'check_node', node_id: id }, function(res) {
		btn.prop('disabled', false).text('Check');
		if (!res || !res.ok) {
			showToast((res && res.error) ? res.error : 'Lỗi kiểm tra node', true);
			return;
		}
		var n = res.node;
		if (n.status === 'ok') showToast(n.name + ': SỐNG (' + n.latency_ms + 'ms) - IP: ' + n.exit_ip + ' (' + n.country + ')', false);
		else showToast(n.name + ': CHẾT (' + (n.check_err || 'Timeout') + ')', true);
		loadState(true);
	});
}

function checkAllNodes() {
	apiCall({ action: 'check_all' }, function(res) {
		if (!res || !res.ok) {
			showToast((res && res.error) ? res.error : 'Không thể bắt đầu Check All', true);
			return;
		}
		showToast('Đang kiểm tra song song ' + (res.total || 0) + ' node (không ảnh hưởng các thiết bị đang chạy)...', false);
		loadState(true);
	});
}

function deleteNode(id) {
	apiCall({ action: 'delete_node', node_id: id }, function(res) {
		if (!res || !res.ok) {
			showToast((res && res.error) ? res.error : 'Không thể xóa node', true);
			return;
		}
		showToast('Đã xóa node.', false);
		loadState(true);
	});
}

function clearDeadNodes() {
	apiCall({ action: 'clear_dead_nodes' }, function(res) {
		if (!res || !res.ok) {
			showToast((res && res.error) ? res.error : 'Lỗi khi dọn node chết', true);
			return;
		}
		showToast('Đã dọn sạch ' + (res.removed || 0) + ' node chết (các node đang gán cho thiết bị được giữ an toàn).', false);
		loadState(true);
	});
}

function renderSubs(subs) {
	var tbody = $j('#tbl_subs tbody');
	tbody.empty();
	if (!subs.length) {
		tbody.append('<tr><td colspan="5" style="text-align:center;color:#777;">Chưa có LinkSub VPN nào.</td></tr>');
		return;
	}
	for (var i = 0; i < subs.length; i++) {
		var s = subs[i];
		tbody.append('<tr>' +
			'<td><b>' + escHtml(s.name) + '</b></td>' +
			'<td style="word-break:break-all;max-width:260px;">' + escHtml(s.url) + '</td>' +
			'<td>' + s.node_count + '</td>' +
			'<td>' + escHtml(s.updated_at || '-') + '</td>' +
			'<td style="white-space:nowrap;">' +
				'<button type="button" class="btn btn-mini btn-info" onclick="updateSub(\'' + escHtml(s.id) + '\')">Cập nhật</button> ' +
				'<button type="button" class="btn btn-mini btn-danger" onclick="deleteSub(\'' + escHtml(s.id) + '\')">Xóa</button>' +
			'</td>' +
		'</tr>');
	}
}

function addSub() {
	var name = $j('#sub_name').val().trim();
	var url = $j('#sub_url').val().trim();
	if (!url) {
		showToast('Vui lòng nhập đường dẫn LinkSub (http:// hoặc https://)', true);
		return;
	}
	showToast('Đang tải và giải mã LinkSub...', false);
	apiCall({ action: 'add_sub', sub_name: name, sub_url: url }, function(res) {
		if (!res || !res.ok) {
			showToast((res && res.error) ? res.error : 'Tải LinkSub thất bại', true);
			return;
		}
		$j('#sub_name').val('');
		$j('#sub_url').val('');
		showToast('Đã tải thành công ' + res.count + ' node từ LinkSub!', false);
		loadState(true);
	});
}

function updateSub(id) {
	showToast('Đang cập nhật lại LinkSub...', false);
	apiCall({ action: 'update_sub', sub_id: id }, function(res) {
		if (!res || !res.ok) {
			showToast((res && res.error) ? res.error : 'Cập nhật LinkSub thất bại', true);
			return;
		}
		showToast('Đã cập nhật LinkSub: ' + res.count + ' node!', false);
		loadState(true);
	});
}

function deleteSub(id) {
	apiCall({ action: 'delete_sub', sub_id: id }, function(res) {
		if (!res || !res.ok) {
			showToast((res && res.error) ? res.error : 'Không thể xóa LinkSub', true);
			return;
		}
		showToast('Đã xóa LinkSub.', false);
		loadState(true);
	});
}

function loadLogs() {
	apiCall({ action: 'logs' }, function(res) {
		if (!res || !res.ok) return;
		$j('#log_app').val(res.app_log || '(Chưa có nhật ký)');
		$j('#log_xray').val(res.xray_log || '(Chưa có nhật ký Xray)');
	});
}
</script>
</head>

<body onload="initial();" onunLoad="return unload_body();">

<div class="wrapper">
	<div class="container-fluid" style="padding-right: 0px">
		<div class="row-fluid">
			<div class="span3"><center><div id="logo"></div></center></div>
			<div class="span9"><div id="TopBanner"></div></div>
		</div>
	</div>

	<div id="Loading" class="popup_bg"></div>

	<div class="container-fluid">
		<div class="row-fluid">
			<div class="span3">
				<div class="well sidebar-nav side_nav" style="padding: 0px;">
					<ul id="mainMenu" class="clearfix"></ul>
					<ul class="clearfix">
						<li><div id="subMenu" class="accordion"></div></li>
					</ul>
				</div>
			</div>

			<div class="span9">
				<div class="box well grad_colour_dark_blue">
					<h2 class="box_head round_top">VPN / Proxy Pro — Quản lý từng thiết bị &amp; Chống rò rỉ IP</h2>
					<div class="round_bottom" style="padding: 12px;">

						<div id="vk_toast" class="vk-toast"></div>

						<div class="vk-card">
							<table width="100%">
								<tr>
									<td><b>Lõi Xray-core:</b> <span id="st_xray">...</span></td>
									<td><b>Kho Node:</b> <span id="st_nodes">...</span></td>
									<td><b>Thiết bị LAN:</b> <span id="st_devs">...</span></td>
									<td style="text-align:right;">
										<span id="st_time" class="vk-small"></span>
										<button type="button" class="btn btn-mini" onclick="loadState()">Làm mới</button>
									</td>
								</tr>
							</table>
						</div>

						<ul class="nav nav-tabs vk-tabs" id="vk_nav">
							<li class="active"><a href="javascript:void(0)" onclick="switchTab('devices', this)">1. Thiết bị LAN (Gắn Proxy riêng)</a></li>
							<li><a href="javascript:void(0)" onclick="switchTab('nodes', this)">2. Kho VPN / Proxy &amp; Check</a></li>
							<li><a href="javascript:void(0)" onclick="switchTab('subs', this)">3. Link Subscription (LinkSub)</a></li>
							<li><a href="javascript:void(0)" onclick="switchTab('logs', this)">4. Nhật ký (Log)</a></li>
						</ul>

						<!-- TAB 1: DEVICES -->
						<div id="pane_devices" class="vk-pane">
							<div class="vk-card">
								<div style="margin-bottom:6px;">
									<label style="display:inline-block;margin-right:15px;"><input type="checkbox" id="g_enabled"> <b>Bật hệ thống VPN / Proxy Pro</b></label>
									<label style="display:inline-block;margin-right:15px;"><input type="checkbox" id="g_webrtc"> Chặn WebRTC toàn cục</label>
									<label style="display:inline-block;margin-right:15px;"><input type="checkbox" id="g_apiso"> Cô lập Wi-Fi nội bộ (AP Isolation)</label>
								</div>
								<div>
									<b>Mặc định cho thiết bị mới:</b>
									<select id="g_def_mode" class="vk-mode" onchange="$j('#g_def_node').toggle($j(this).val()==='proxy')">
										<option value="direct">Mạng gốc</option>
										<option value="proxy">Qua Proxy mặc định</option>
										<option value="block">Chặn mạng</option>
									</select>
									<select id="g_def_node" class="vk-select" style="display:none;"></select>
									<button type="button" class="btn btn-small btn-success" onclick="saveGlobal()" style="margin-left:8px;">Lưu cấu hình chung</button>
								</div>
								<div class="vk-small" style="margin-top:6px;">
									* Cơ chế <b>Chuyển nóng độc lập (Hot-Swap) + Kill-Switch cứng</b>: khi đổi Proxy cho 1 thiết bị, chỉ riêng thiết bị đó được chuyển luồng trong ~0.1s (mọi gói tin rò rỉ bị đẩy vào hố đen), <b>các thiết bị khác hoàn toàn không bị ngắt kết nối hay lộ IP gốc</b>.
								</div>
							</div>

							<table class="table table-bordered table-striped vk-table" id="tbl_devices">
								<thead>
									<tr>
										<th>Thiết bị (IP / MAC)</th>
										<th>Chế độ</th>
										<th>Node VPN / Proxy riêng</th>
										<th class="vk-chk-col" title="Khóa cứng WAN gốc chống lộ IP">Kill-Switch</th>
										<th class="vk-chk-col" title="Chặn STUN/TURN/QUIC/mDNS">Chặn WebRTC</th>
										<th class="vk-chk-col" title="Cô lập L2/L3 giữa các máy trong LAN">Cô lập</th>
										<th class="vk-chk-col" title="Chặn truy cập trang quản trị router">Chặn Admin</th>
										<th>Lưu</th>
									</tr>
								</thead>
								<tbody></tbody>
							</table>

							<div class="vk-card">
								<b>Thêm nhanh thiết bị theo địa chỉ MAC (kể cả chưa kết nối):</b>
								<input type="text" id="m_mac" placeholder="AA:BB:CC:DD:EE:FF" style="width:150px;margin:0 6px;">
								<input type="text" id="m_name" placeholder="Tên gợi nhớ (VD: iPhone 01)" style="width:180px;margin:0 6px;">
								<button type="button" class="btn btn-small btn-info" onclick="addManualDevice()">Thêm thiết bị</button>
							</div>
						</div>

						<!-- TAB 2: NODES & BULK IMPORT -->
						<div id="pane_nodes" class="vk-pane" style="display:none;">
							<div class="vk-card">
								<b>Nhập hàng loạt VPN / Proxy</b>
								<span class="vk-small">(mỗi dòng 1 link: <code>vmess://</code>, <code>vless://</code>, <code>trojan://</code>, <code>ss://</code>, <code>socks5://</code>, <code>http://</code>, <code>ip:port:user:pass</code>, <code>ip:port</code> hoặc chuỗi Base64)</span>
								<textarea id="bulk_text" rows="5" style="width:98%;margin-top:6px;font-family:monospace;font-size:12px;" placeholder="vless://...&#10;vmess://...&#10;trojan://...&#10;socks5://user:pass@1.2.3.4:1080#Proxy-VN&#10;1.2.3.4:8080:user:pass"></textarea>
								<div style="margin-top:6px;">
									Loại mặc định cho dòng thô (<code>ip:port</code>):
									<select id="bulk_raw_proto" style="width:105px;margin:0 8px 0 4px;height:26px;">
										<option value="socks5">SOCKS5</option>
										<option value="http">HTTP</option>
									</select>
									<button type="button" class="btn btn-small btn-primary" onclick="importBulkNodes()">Nhập danh sách</button>
									<button type="button" class="btn btn-small btn-info" onclick="checkAllNodes()" style="margin-left:8px;">Check tất cả Proxy</button>
									<button type="button" class="btn btn-small btn-warning" onclick="clearDeadNodes()" style="margin-left:4px;">Xóa node chết</button>
									<span id="vk_check_status" style="display:none;margin-left:10px;font-weight:bold;color:#2980b9;"></span>
								</div>
							</div>

							<div style="margin-bottom:8px;">
								<input type="text" id="node_filter" placeholder="Tìm nhanh theo tên, giao thức, IP, quốc gia..." style="width:320px;margin-bottom:0;" onkeyup="if(vkData) renderNodes(vkData.config.nodes||[])">
							</div>

							<table class="table table-bordered table-striped vk-table" id="tbl_nodes">
								<thead>
									<tr>
										<th>Tên Node / Máy chủ</th>
										<th>Giao thức</th>
										<th>Trạng thái / Ping</th>
										<th>IP thoát / Quốc gia / ISP</th>
										<th>Thao tác</th>
									</tr>
								</thead>
								<tbody></tbody>
							</table>
						</div>

						<!-- TAB 3: SUBSCRIPTIONS -->
						<div id="pane_subs" class="vk-pane" style="display:none;">
							<div class="vk-card">
								<b>Thêm Link Subscription (LinkSub VPN / Proxy):</b>
								<div style="margin-top:6px;">
									<input type="text" id="sub_name" placeholder="Tên gói (VD: Sub VN-US)" style="width:160px;margin-right:6px;">
									<input type="text" id="sub_url" placeholder="https://example.com/sub/..." style="width:380px;margin-right:6px;">
									<button type="button" class="btn btn-small btn-primary" onclick="addSub()">Tải &amp; Lưu LinkSub</button>
								</div>
								<div class="vk-small" style="margin-top:4px;">
									* Hỗ trợ tự giải mã Base64 và trích xuất toàn bộ VMess / VLESS / Trojan / Shadowsocks / SOCKS5 / HTTP. Khi cập nhật/xóa LinkSub, các node đang được gán cho thiết bị sẽ được bảo vệ không bị xóa đột ngột.
								</div>
							</div>

							<table class="table table-bordered table-striped vk-table" id="tbl_subs">
								<thead>
									<tr>
										<th>Tên LinkSub</th>
										<th>Đường dẫn URL</th>
										<th>Số Node</th>
										<th>Cập nhật lúc</th>
										<th>Thao tác</th>
									</tr>
								</thead>
								<tbody></tbody>
							</table>
						</div>

						<!-- TAB 4: LOGS -->
						<div id="pane_logs" class="vk-pane" style="display:none;">
							<div style="margin-bottom:8px;">
								<button type="button" class="btn btn-small btn-info" onclick="loadLogs()">Tải lại Nhật ký</button>
							</div>
							<b>Nhật ký VKProxy (Chuyển Proxy / Tường lửa / Chống rò rỉ):</b>
							<textarea id="log_app" class="vk-log" readonly></textarea>
							<br><br>
							<b>Nhật ký lõi Xray-core:</b>
							<textarea id="log_xray" class="vk-log" readonly></textarea>
						</div>

					</div>
				</div>
			</div>
		</div>
	</div>

	<div id="footer"></div>
</div>

</body>
</html>
