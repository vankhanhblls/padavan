<!DOCTYPE html>
<html>
<head>
<title><#Web_Title#> - Mesh Wi-Fi</title>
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
.vk-badge { display: inline-block; padding: 2px 6px; border-radius: 3px; font-size: 11px; font-weight: bold; color: #fff; }
.vk-ok { background: #2e8b57; }
.vk-fail { background: #c0392b; }
.vk-info { background: #2980b9; }
.vk-warn { background: #d68910; }
.vk-lan { background: #5d6d7e; }
.vk-card { background: #f9fafb; border: 1px solid #ddd; border-radius: 4px; padding: 10px 12px; margin-bottom: 10px; }
.vk-table th, .vk-table td { vertical-align: middle !important; font-size: 11.5px; padding: 5px 6px !important; }
.vk-toast { display:none; padding: 8px 12px; border-radius: 4px; margin-bottom: 10px; font-weight: bold; }
.vk-toast-ok { background: #dff0d8; color: #3c763d; border: 1px solid #d6e9c6; }
.vk-toast-err { background: #f2dede; color: #a94442; border: 1px solid #ebccd1; }
.vk-small { font-size: 11px; color: #666; }
.vk-embed-body { background: #fff !important; padding: 6px !important; margin: 0 !important; }
.vk-topo-wrap { background: #fff; border: 1px solid #dce3e8; border-radius: 5px; padding: 12px 10px; text-align: center; overflow-x: auto; }
.vk-topo-tier { display: flex; justify-content: center; flex-wrap: wrap; gap: 14px; position: relative; }
.vk-topo-node { border: 2px solid #bdc3c7; border-radius: 6px; background: #fdfefe; padding: 8px 10px; min-width: 155px; max-width: 210px; text-align: left; cursor: pointer; transition: border-color 0.15s, box-shadow 0.15s; box-sizing: border-box; }
.vk-topo-node:hover { border-color: #2980b9; box-shadow: 0 2px 8px rgba(41,128,185,0.18); }
.vk-topo-node.active { border-color: #2980b9; background: #eef6fc; box-shadow: 0 2px 10px rgba(41,128,185,0.25); }
.vk-topo-node.master { border-color: #27ae60; background: #f2fbf6; }
.vk-topo-node.master.active { border-color: #1e8449; background: #e6f7ed; }
.vk-topo-node.offline { border-color: #e74c3c; background: #fdf2f2; opacity: 0.85; }
.vk-topo-wan { display: inline-block; border: 1px solid #95a5a6; border-radius: 20px; background: #f4f6f7; padding: 4px 14px; font-size: 11.5px; font-weight: bold; color: #34495e; }
.vk-topo-line-v { width: 2px; height: 18px; background: #27ae60; margin: 0 auto; }
.vk-topo-legend { display: flex; justify-content: center; flex-wrap: wrap; gap: 14px; margin-top: 10px; font-size: 11px; color: #555; }
.vk-filter-bar { display: flex; flex-wrap: wrap; align-items: center; gap: 6px; margin-bottom: 8px; }
.vk-pill { display: inline-block; padding: 3px 9px; border-radius: 12px; font-size: 11px; border: 1px solid #ccc; background: #fff; color: #333; cursor: pointer; }
.vk-pill.active { background: #2980b9; border-color: #2980b9; color: #fff; font-weight: bold; }
</style>

<script>
var $j = jQuery.noConflict();
var isEmbed = (location.search.indexOf('embed=1') >= 0);
var meshRetry = 0;
var meshData = null;
var selectedNodeFilter = 'ALL'; // 'ALL' or MAC of selected Mesh unit
var meshAutoTimer = null;

function showToast(msg, isErr) {
	var el = $j('#vk_toast');
	el.removeClass('vk-toast-ok vk-toast-err').addClass(isErr ? 'vk-toast-err' : 'vk-toast-ok');
	el.text(msg).stop(true, true).fadeIn(150);
	clearTimeout(window._vkToastT);
	window._vkToastT = setTimeout(function(){ el.fadeOut(400); }, 5000);
}

function apiGet(action, cb) {
	$j.ajax({
		url: '/vkproxy.cgi?action=' + encodeURIComponent(action) + '&_=' + (new Date().getTime()),
		type: 'GET', cache: false, dataType: 'json', timeout: 20000,
		success: function(res) { if (cb) cb(res); },
		error: function(xhr, status) { if (cb) cb({ ok: false, error: 'Lỗi kết nối (' + status + ')' }); }
	});
}

function apiPost(payload, cb) {
	$j.ajax({
		url: '/vkproxy.cgi?_=' + (new Date().getTime()), type: 'POST', cache: false,
		contentType: 'application/json; charset=utf-8', data: JSON.stringify(payload), dataType: 'json', timeout: 25000,
		success: function(res) { if (cb) cb(res); },
		error: function(xhr, status) { if (cb) cb({ ok: false, error: 'Lỗi kết nối (' + status + ')' }); }
	});
}

function escHtml(s) {
	if (s === null || s === undefined) return '';
	return String(s).replace(/&/g,'&amp;').replace(/</g,'&lt;').replace(/>/g,'&gt;').replace(/"/g,'&quot;');
}

function onRoleChange() {
	var r = $j('#mesh_role').val();
	$j('#row_node_opts').toggle(r === 'node');
	$j('#box_master_peers').toggle(r === 'master');
	$j('#box_node_status').toggle(r === 'node');
	$j('#btn_sync_all').toggle(r === 'master');
}

function selectMeshFilter(nodeMac) {
	selectedNodeFilter = nodeMac || 'ALL';
	if (meshData) {
		renderTopology(meshData);
		renderMeshClients(meshData);
	}
}

function renderTopology(res) {
	var m = res.mesh || {};
	var peers = res.peers || [];
	var masterClients = res.master_clients || [];
	var masterMac = res.local_mac || '';
	var masterName = res.master_name || 'Bộ phát chính (Master)';
	var masterIp = res.local_ip || '192.168.2.1';

	var html = '';
	html += '<div><span class="vk-topo-wan">Internet / Mạng WAN</span></div>';
	html += '<div class="vk-topo-line-v"></div>';

	if (m.role === 'node') {
		var linkedCls = res.linked ? 'master' : 'offline';
		html += '<div class="vk-topo-tier">';
		html += '<div class="vk-topo-node ' + linkedCls + '" onclick="selectMeshFilter(\'ALL\')">' +
			'<div><span class="vk-badge ' + (res.linked ? 'vk-ok' : 'vk-fail') + '">BỘ PHÁT CHÍNH</span></div>' +
			'<div style="font-weight:bold;margin-top:4px;">' + escHtml(m.master_ip || '192.168.2.1') + '</div>' +
			'<div class="vk-small">' + (res.linked ? 'Đã ghép nối đồng bộ' : escHtml(res.last_error || 'Chưa kết nối')) + '</div>' +
		'</div>';
		html += '</div>';
		html += '<div style="margin:2px auto;font-size:11px;color:#2980b9;">' +
			(m.backhaul === 'wireless' ? '┄┄ Không dây 5GHz ┄┄' : '━━ Dây mạng LAN ━━') +
		'</div>';
		html += '<div class="vk-topo-tier">';
		html += '<div class="vk-topo-node active" onclick="selectMeshFilter(\'ALL\')">' +
			'<div><span class="vk-badge vk-info">CỤC MESH NÀY</span></div>' +
			'<div style="font-weight:bold;margin-top:4px;">' + escHtml(m.node_name || 'Cục Mesh') + '</div>' +
			'<div class="vk-small">' + escHtml(masterIp) + ' | ' + escHtml(masterMac) + '</div>' +
			'<div style="margin-top:4px;"><span class="vk-badge vk-ok">' + masterClients.length + ' thiết bị đang bám</span></div>' +
		'</div>';
		html += '</div>';
		$j('#mesh_topo_box').html(html);
		return;
	}

	// Master or Standalone view
	var mActive = (selectedNodeFilter === masterMac) ? ' active' : '';
	html += '<div class="vk-topo-tier">';
	html += '<div class="vk-topo-node master' + mActive + '" onclick="selectMeshFilter(\'' + escHtml(masterMac) + '\')" title="Bấm để lọc thiết bị đang kết nối vào Bộ phát chính">' +
		'<div style="display:flex;justify-content:space-between;align-items:center;">' +
			'<span class="vk-badge vk-ok">' + (m.role === 'master' ? 'BỘ PHÁT CHÍNH' : 'ROUTER ĐỘC LẬP') + '</span>' +
			'<span class="vk-badge vk-info">' + masterClients.length + ' máy</span>' +
		'</div>' +
		'<div style="font-weight:bold;margin-top:4px;">' + escHtml(masterName) + '</div>' +
		'<div class="vk-small">' + escHtml(masterIp) + '<br>' + escHtml(masterMac) + '</div>' +
	'</div>';
	html += '</div>';

	if (peers.length > 0) {
		// Draw clean SVG connector lines from Master center to each Mesh Node
		var cnt = peers.length;
		var svgW = Math.max(360, cnt * 185);
		var midX = svgW / 2;
		html += '<div style="width:100%;overflow:hidden;line-height:0;">' +
			'<svg viewBox="0 0 ' + svgW + ' 38" style="width:100%;max-width:' + svgW + 'px;height:38px;">';
		for (var i = 0; i < cnt; i++) {
			var p = peers[i];
			var targetX = (svgW / cnt) * (i + 0.5);
			var stroke = p.online ? (p.backhaul === 'wireless' ? '#2980b9' : '#27ae60') : '#c0392b';
			var dash = (!p.online || p.backhaul === 'wireless') ? ' stroke-dasharray="6,4"' : '';
			html += '<path d="M ' + midX + ' 0 C ' + midX + ' 20, ' + targetX + ' 18, ' + targetX + ' 38" fill="none" stroke="' + stroke + '" stroke-width="2.2"' + dash + '/>';
		}
		html += '</svg></div>';

		html += '<div class="vk-topo-tier">';
		for (var i = 0; i < peers.length; i++) {
			var p = peers[i];
			var cls = p.online ? '' : ' offline';
			if (selectedNodeFilter === p.mac) cls += ' active';
			var bhLabel = p.backhaul === 'wireless' ? 'Không dây 5GHz' : 'Dây mạng LAN';
			var stBadge = p.online ? '<span class="vk-badge vk-ok">ONLINE</span>' : '<span class="vk-badge vk-fail">OFFLINE</span>';
			html += '<div class="vk-topo-node' + cls + '" onclick="selectMeshFilter(\'' + escHtml(p.mac) + '\')" title="Bấm để lọc thiết bị đang kết nối vào cục Mesh này">' +
				'<div style="display:flex;justify-content:space-between;align-items:center;">' +
					stBadge +
					'<span class="vk-badge vk-info">' + (p.client_count || 0) + ' máy</span>' +
				'</div>' +
				'<div style="font-weight:bold;margin-top:4px;">' + escHtml(p.name || 'Cục Mesh') + '</div>' +
				'<div class="vk-small">' + escHtml(p.ip || '-') + ' • ' + bhLabel + '<br>' + escHtml(p.mac) + '</div>' +
			'</div>';
		}
		html += '</div>';
	} else if (m.role === 'master') {
		html += '<div class="vk-small" style="margin-top:8px;">Chưa có cục Mesh phụ nào kết nối. Hãy cấu hình router phụ với vai trò "Cục Mesh" cùng mật khẩu ghép nối.</div>';
	}

	html += '<div class="vk-topo-legend">' +
		'<span><b style="color:#27ae60;">━━</b> Kết nối dây LAN</span>' +
		'<span><b style="color:#2980b9;">┄┄</b> Kết nối không dây 5GHz</span>' +
		'<span><b style="color:#c0392b;">┄┄</b> Ngoại tuyến</span>' +
		'<span>• Bấm vào từng cục Mesh để lọc thiết bị đang kết nối</span>' +
	'</div>';

	$j('#mesh_topo_box').html(html);
}

function renderSignalCell(c) {
	if (!c.rssi || c.rssi === 0) {
		if (c.band === 'Dây LAN') return '<span class="vk-badge vk-lan">Cắm dây</span>';
		return '<span class="vk-small">-</span>';
	}
	var cls = 'vk-ok', txt = 'Mạnh';
	if (c.rssi < -75) { cls = 'vk-fail'; txt = 'Yếu'; }
	else if (c.rssi < -65) { cls = 'vk-warn'; txt = 'Trung bình'; }
	return '<span class="vk-badge ' + cls + '">' + c.rssi + ' dBm</span> <span class="vk-small">(' + txt + ')</span>';
}

function renderMeshClients(res) {
	var all = res.all_clients || [];
	var peers = res.peers || [];
	var masterMac = res.local_mac || '';
	var masterName = res.master_name || 'Bộ phát chính';
	var masterClients = res.master_clients || [];

	// Render quick filter pills
	var pills = '<span class="vk-pill ' + (selectedNodeFilter === 'ALL' ? 'active' : '') + '" onclick="selectMeshFilter(\'ALL\')">Tất cả (' + all.length + ')</span>';
	pills += '<span class="vk-pill ' + (selectedNodeFilter === masterMac ? 'active' : '') + '" onclick="selectMeshFilter(\'' + escHtml(masterMac) + '\')">' + escHtml(masterName) + ' (' + masterClients.length + ')</span>';
	for (var i = 0; i < peers.length; i++) {
		var p = peers[i];
		pills += '<span class="vk-pill ' + (selectedNodeFilter === p.mac ? 'active' : '') + '" onclick="selectMeshFilter(\'' + escHtml(p.mac) + '\')">' + escHtml(p.name || p.ip) + ' (' + (p.client_count || 0) + ')</span>';
	}
	$j('#mesh_client_pills').html(pills);

	var q = ($j('#mesh_client_search').val() || '').toLowerCase().trim();
	var tbody = $j('#tbl_mesh_clients tbody');
	tbody.empty();
	var shown = 0;

	for (var i = 0; i < all.length; i++) {
		var c = all[i];
		if (selectedNodeFilter !== 'ALL' && c.node_mac !== selectedNodeFilter) continue;
		var hay = ((c.hostname||'') + ' ' + (c.ip||'') + ' ' + (c.mac||'') + ' ' + (c.node_name||'') + ' ' + (c.band||'')).toLowerCase();
		if (q && hay.indexOf(q) < 0) continue;
		shown++;

		var nodeBadge = (c.node_role === 'master')
			? '<span class="vk-badge vk-ok">' + escHtml(c.node_name || 'Bộ phát chính') + '</span>'
			: '<span class="vk-badge vk-info">' + escHtml(c.node_name || 'Cục Mesh') + '</span>';

		var bandBadge = '<span class="vk-badge vk-lan">' + escHtml(c.band || 'LAN') + '</span>';
		if (c.band === 'Wi-Fi 5G') bandBadge = '<span class="vk-badge vk-info">Wi-Fi 5G</span>';
		else if (c.band === 'Wi-Fi 2.4G') bandBadge = '<span class="vk-badge vk-warn">Wi-Fi 2.4G</span>';

		var proxyTxt = escHtml(c.proxy_label || 'Mặc định');

		tbody.append('<tr>' +
			'<td><b>' + escHtml(c.hostname || 'Thiết bị') + '</b><div class="vk-small">' + escHtml(c.ip || '-') + ' | ' + escHtml(c.mac) + '</div></td>' +
			'<td>' + nodeBadge + '</td>' +
			'<td>' + bandBadge + '</td>' +
			'<td>' + renderSignalCell(c) + '</td>' +
			'<td><span class="vk-small">' + proxyTxt + '</span></td>' +
		'</tr>');
	}

	if (!shown) {
		tbody.append('<tr><td colspan="5" style="text-align:center;color:#777;">Không có thiết bị client nào phù hợp bộ lọc hiện tại.</td></tr>');
	}
}

function loadMeshState(silent) {
	apiGet('mesh_state', function(res) {
		if (!res || !res.ok) {
			if (meshRetry < 5) {
				meshRetry++;
				setTimeout(function(){ loadMeshState(true); }, 1000);
			}
			if (!silent) showToast((res && res.error) ? res.error : 'Đang tải trạng thái Mesh...', true);
			return;
		}
		meshRetry = 0;
		meshData = res;
		var m = res.mesh || {};
		var roleText = 'Độc lập';
		if (m.role === 'master') roleText = 'Bộ phát chính';
		else if (m.role === 'node') roleText = 'Cục Mesh phụ';

		$j('#m_role_badge').html('<span class="vk-badge ' + (m.role === 'off' ? 'vk-fail' : 'vk-ok') + '">' + roleText + '</span>');
		$j('#m_local_mac').text(res.local_mac || '-');
		$j('#m_time').text(res.router_time || '');

		$j('#mesh_role').val(m.role || 'off');
		$j('#mesh_key').val(m.mesh_key || 'VanKhanh2026');
		$j('#mesh_node_name').val(m.node_name || 'Mesh-Node');
		$j('#mesh_backhaul').val(m.backhaul || 'wired');
		$j('#mesh_master_ip').val(m.master_ip || '192.168.2.1');
		$j('#mesh_rssi').val(m.roaming_rssi || -78);
		$j('#mesh_sync_wifi').prop('checked', m.sync_wifi !== false);
		onRoleChange();

		if (m.role === 'node') {
			$j('#node_link_st').html(res.linked
				? '<span class="vk-badge vk-ok">ĐÃ KẾT NỐI BỘ PHÁT CHÍNH</span>'
				: '<span class="vk-badge vk-fail">CHƯA KẾT NỐI</span> <span class="vk-small">' + escHtml(res.last_error || 'Đang dò tìm bộ phát chính...') + '</span>');
		}

		renderTopology(res);
		renderMeshClients(res);

		var peers = res.peers || [];
		var tbody = $j('#tbl_peers tbody');
		tbody.empty();
		if (!peers.length) {
			tbody.append('<tr><td colspan="6" style="text-align:center;color:#777;">Chưa có cục Mesh phụ nào đang kết nối.</td></tr>');
		} else {
			for (var i = 0; i < peers.length; i++) {
				var p = peers[i];
				var st = p.online ? '<span class="vk-badge vk-ok">ĐANG HOẠT ĐỘNG</span>' : '<span class="vk-badge vk-fail">NGOẠI TUYẾN</span>';
				var bh = p.backhaul === 'wireless' ? 'Không dây 5GHz' : 'Dây mạng LAN';
				tbody.append('<tr>' +
					'<td><b>' + escHtml(p.name || 'Cục Mesh') + '</b><div class="vk-small">' + escHtml(p.mac) + '</div></td>' +
					'<td>' + escHtml(p.ip || '-') + '</td>' +
					'<td>' + bh + '</td>' +
					'<td><a href="javascript:void(0)" onclick="selectMeshFilter(\'' + escHtml(p.mac) + '\')"><span class="vk-badge vk-info">' + (p.client_count || 0) + ' thiết bị</span></a></td>' +
					'<td>' + st + '<div class="vk-small">' + escHtml(p.last_seen || '') + '</div></td>' +
					'<td style="white-space:nowrap;">' +
						'<button type="button" class="btn btn-mini btn-warning" onclick="rebootPeer(\'' + escHtml(p.ip) + '\')">Khởi động lại</button> ' +
						'<button type="button" class="btn btn-mini btn-danger" onclick="removePeer(\'' + escHtml(p.mac) + '\')">Gỡ bỏ</button>' +
					'</td>' +
				'</tr>');
			}
		}
	});
}

function saveMesh() {
	var role = $j('#mesh_role').val();
	if (role === 'node' && !confirm('Chuyển sang chế độ Cục Mesh phụ sẽ tắt DHCP trên thiết bị này để đồng bộ trực tiếp với Bộ phát chính. Bạn có muốn tiếp tục?')) {
		return;
	}
	var payload = {
		action: 'mesh_save',
		mesh_role: role,
		mesh_key: $j('#mesh_key').val().trim(),
		mesh_node_name: $j('#mesh_node_name').val().trim(),
		mesh_backhaul: $j('#mesh_backhaul').val(),
		mesh_master_ip: $j('#mesh_master_ip').val().trim(),
		mesh_roaming_rssi: parseInt($j('#mesh_rssi').val(), 10) || -78,
		mesh_sync_wifi: $j('#mesh_sync_wifi').is(':checked')
	};
	showToast('Đang lưu và áp dụng cài đặt Mesh...', false);
	apiPost(payload, function(res) {
		if (!res || !res.ok) { showToast((res && res.error) ? res.error : 'Lưu cài đặt Mesh thất bại', true); return; }
		showToast('Đã lưu cài đặt Mesh thành công!', false);
		loadMeshState(true);
	});
}

function syncAllPeers() {
	showToast('Đang đồng bộ tên Wi-Fi xuống các cục Mesh...', false);
	apiPost({ action: 'mesh_sync_all' }, function(res) {
		if (!res || !res.ok) { showToast((res && res.error) ? res.error : 'Đồng bộ thất bại', true); return; }
		showToast('Đã đồng bộ Wi-Fi thành công tới ' + (res.synced || 0) + ' cục Mesh!', false);
	});
}

function rebootPeer(ip) {
	if (!confirm('Khởi động lại cục Mesh ' + ip + '?')) return;
	apiPost({ action: 'mesh_reboot_node', peer_ip: ip }, function(res) {
		if (!res || !res.ok) { showToast((res && res.error) ? res.error : 'Không gửi được lệnh', true); return; }
		showToast('Đã gửi lệnh khởi động lại tới cục Mesh ' + ip, false);
	});
}

function removePeer(mac) {
	apiPost({ action: 'mesh_remove_node', peer_mac: mac }, function(res) {
		if (!res || !res.ok) return;
		showToast('Đã gỡ cục Mesh khỏi danh sách.', false);
		loadMeshState(true);
	});
}

function vkMeshBoot() {
	try {
		if (isEmbed) {
			$j('body').addClass('vk-embed-body');
			$j('#vk_outer_header, #vk_outer_sidebar, #footer').hide();
			$j('#vk_main_col').removeClass('span9').addClass('span12');
			$j('#vk_expand_btn').show();
		} else {
			show_banner(0);
			show_menu(10, -1, 0);
			show_footer();
		}
	} catch(e) {}
	loadMeshState(true);
	meshAutoTimer = setInterval(function(){ loadMeshState(true); }, 15000);
}
</script>
</head>

<body onunLoad="return unload_body();">
<div class="wrapper">
	<div id="vk_outer_header" class="container-fluid" style="padding-right: 0px">
		<div class="row-fluid">
			<div class="span3"><center><div id="logo"></div></center></div>
			<div class="span9"><div id="TopBanner"></div></div>
		</div>
	</div>
	<div id="Loading" class="popup_bg"></div>
	<div id="tabMenu" style="display:none;"></div>

	<div class="container-fluid" style="padding:0;">
		<div class="row-fluid">
			<div id="vk_outer_sidebar" class="span3">
				<div class="well sidebar-nav side_nav" style="padding: 0px;">
					<ul id="mainMenu" class="clearfix"></ul>
					<ul class="clearfix"><li><div id="subMenu" class="accordion"></div></li></ul>
				</div>
			</div>

			<div id="vk_main_col" class="span9">
				<div class="box well grad_colour_dark_blue" style="margin-bottom:0;">
					<h2 class="box_head round_top" style="display:flex;justify-content:space-between;align-items:center;">
						<span>Hệ thống Mesh Wi-Fi &amp; Sơ đồ kết nối</span>
						<a id="vk_expand_btn" href="/vkmesh.asp" target="_top" class="btn btn-mini btn-info" style="display:none;margin-right:8px;">Mở toàn màn hình</a>
					</h2>
					<div class="round_bottom" style="padding: 10px;">
						<div id="vk_toast" class="vk-toast"></div>

						<div class="vk-card">
							<table width="100%">
								<tr>
									<td><b>Chế độ hiện tại:</b> <span id="m_role_badge">...</span></td>
									<td><b>Địa chỉ MAC:</b> <span id="m_local_mac" style="font-family:monospace;">-</span></td>
									<td style="text-align:right;">
										<span id="m_time" class="vk-small" style="margin-right:6px;"></span>
										<button type="button" class="btn btn-mini btn-primary" onclick="loadMeshState()">Làm mới</button>
									</td>
								</tr>
							</table>
							<div class="vk-small" style="margin-top:6px;">
								* Ghép nối đồng bộ nhiều bộ phát Wi-Fi thành một mạng thống nhất, tự động chuyển vùng mượt mà và theo dõi trực tiếp thiết bị đang kết nối vào từng cục Mesh.
							</div>
						</div>

						<!-- SƠ ĐỒ MESH (TOPOLOGY MAP) -->
						<div class="vk-card">
							<div style="display:flex;justify-content:space-between;align-items:center;margin-bottom:6px;">
								<b>Sơ đồ mạng Mesh (Topology)</b>
								<span class="vk-small">Tự động cập nhật mỗi 15 giây</span>
							</div>
							<div id="mesh_topo_box" class="vk-topo-wrap">
								<span class="vk-small">Đang tải sơ đồ mạng Mesh...</span>
							</div>
						</div>

						<!-- DANH SÁCH CLIENT ĐANG KẾT NỐI VÀO CỤC MESH NÀO -->
						<div class="vk-card">
							<div style="display:flex;justify-content:space-between;align-items:center;flex-wrap:wrap;gap:6px;margin-bottom:6px;">
								<b>Thiết bị Client đang kết nối theo từng cục Mesh</b>
								<input type="text" id="mesh_client_search" placeholder="Tìm theo tên, IP, MAC, 5G/2.4G..." style="width:220px;margin:0;height:24px;font-size:11.5px;" onkeyup="if(meshData) renderMeshClients(meshData)">
							</div>
							<div id="mesh_client_pills" class="vk-filter-bar"></div>
							<div style="overflow-x:auto;">
								<table class="table table-bordered table-striped vk-table" id="tbl_mesh_clients" style="margin-bottom:0;">
									<thead>
										<tr>
											<th>Thiết bị (Tên / IP / MAC)</th>
											<th>Đang kết nối vào cục Mesh</th>
											<th>Kiểu kết nối</th>
											<th>Tín hiệu sóng</th>
											<th>Chế độ VPN / Proxy</th>
										</tr>
									</thead>
									<tbody><tr><td colspan="5" style="text-align:center;color:#777;">Đang tải danh sách thiết bị...</td></tr></tbody>
								</table>
							</div>
						</div>

						<div id="box_node_status" class="vk-card" style="display:none;">
							<b>Trạng thái kết nối bộ phát chính:</b> <span id="node_link_st">Đang kiểm tra...</span>
						</div>

						<div id="box_master_peers" style="display:none;margin-bottom:10px;">
							<table class="table table-bordered table-striped vk-table" id="tbl_peers">
								<thead>
									<tr>
										<th>Cục Mesh / MAC</th>
										<th>Địa chỉ IP</th>
										<th>Kết nối</th>
										<th>Thiết bị bám</th>
										<th>Trạng thái</th>
										<th>Thao tác</th>
									</tr>
								</thead>
								<tbody></tbody>
							</table>
						</div>

						<!-- CÀI ĐẶT MESH -->
						<div class="vk-card">
							<b style="display:block;margin-bottom:6px;">Cài đặt cấu hình Mesh Wi-Fi</b>
							<table class="table table-condensed" style="margin-bottom:6px;">
								<tr>
									<th width="34%">Vai trò thiết bị</th>
									<td>
										<select id="mesh_role" onchange="onRoleChange()" style="width:250px;margin:0;">
											<option value="off">Tắt Mesh (Chạy độc lập)</option>
											<option value="master">Bộ phát chính (Mesh chính)</option>
											<option value="node">Bộ phát phụ (Cục Mesh)</option>
										</select>
									</td>
								</tr>
								<tr>
									<th>Mật khẩu ghép nối Mesh</th>
									<td>
										<input type="text" id="mesh_key" style="width:225px;margin:0;" placeholder="Nhập mật khẩu ghép nối">
										<span class="vk-small">Đặt giống nhau trên bộ phát chính và các cục Mesh phụ</span>
									</td>
								</tr>
								<tr>
									<th>Độ nhạy chuyển vùng Wi-Fi (dBm)</th>
									<td>
										<input type="number" id="mesh_rssi" value="-78" min="-90" max="-50" style="width:80px;margin:0;">
										<span class="vk-small">Khuyên dùng -78 dBm để chuyển sóng mượt giữa các cục Mesh</span>
									</td>
								</tr>
								<tr>
									<th>Đồng bộ Wi-Fi tự động</th>
									<td>
										<label style="margin:0;"><input type="checkbox" id="mesh_sync_wifi" checked> Tự động đồng bộ tên &amp; mật khẩu Wi-Fi (2.4G / 5G) xuống các cục Mesh</label>
									</td>
								</tr>
								<tbody id="row_node_opts" style="display:none;">
									<tr>
										<th>Tên vị trí cục Mesh này</th>
										<td><input type="text" id="mesh_node_name" style="width:225px;margin:0;" placeholder="VD: Phòng khách, Tầng 2"></td>
									</tr>
									<tr>
										<th>Cách kết nối về bộ phát chính</th>
										<td>
											<select id="mesh_backhaul" style="width:250px;margin:0;">
												<option value="wired">Kết nối dây mạng LAN (Khuyên dùng)</option>
												<option value="wireless">Kết nối không dây (5GHz)</option>
											</select>
										</td>
									</tr>
									<tr>
										<th>Địa chỉ IP bộ phát chính</th>
										<td><input type="text" id="mesh_master_ip" value="192.168.2.1" style="width:160px;margin:0;"></td>
									</tr>
								</tbody>
							</table>
							<button type="button" class="btn btn-small btn-success" onclick="saveMesh()">Lưu &amp; Áp dụng</button>
							<button type="button" id="btn_sync_all" class="btn btn-small btn-info" onclick="syncAllPeers()" style="margin-left:6px;display:none;">Đồng bộ Wi-Fi ngay</button>
						</div>

					</div>
				</div>
			</div>
		</div>
	</div>

	<div id="footer"></div>
</div>
<script>vkMeshBoot();</script>
</body>
</html>
