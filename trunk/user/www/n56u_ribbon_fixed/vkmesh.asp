<!DOCTYPE html>
<html>
<head>
<title><#Web_Title#> - Mesh Wi-Fi (Độc quyền Văn Khánh)</title>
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
.vk-card { background: #f9fafb; border: 1px solid #ddd; border-radius: 4px; padding: 10px 12px; margin-bottom: 10px; }
.vk-table th, .vk-table td { vertical-align: middle !important; font-size: 12px; padding: 6px !important; }
.vk-toast { display:none; padding: 8px 12px; border-radius: 4px; margin-bottom: 10px; font-weight: bold; }
.vk-toast-ok { background: #dff0d8; color: #3c763d; border: 1px solid #d6e9c6; }
.vk-toast-err { background: #f2dede; color: #a94442; border: 1px solid #ebccd1; }
.vk-small { font-size: 11px; color: #666; }
.vk-embed-body { background: #fff !important; padding: 6px !important; margin: 0 !important; }
</style>

<script>
var $j = jQuery.noConflict();
var isEmbed = (location.search.indexOf('embed=1') >= 0);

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
		error: function(xhr, status) { if (cb) cb({ ok: false, error: 'Lỗi kết nối API (' + status + ')' }); }
	});
}

function apiPost(payload, cb) {
	$j.ajax({
		url: '/vkproxy.cgi?_=' + (new Date().getTime()), type: 'POST', cache: false,
		contentType: 'application/json; charset=utf-8', data: JSON.stringify(payload), dataType: 'json', timeout: 25000,
		success: function(res) { if (cb) cb(res); },
		error: function(xhr, status) { if (cb) cb({ ok: false, error: 'Lỗi kết nối API (' + status + ')' }); }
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
}

function loadMeshState() {
	apiGet('mesh_state', function(res) {
		if (!res || !res.ok) {
			showToast((res && res.error) ? res.error : 'Không tải được trạng thái Mesh', true);
			return;
		}
		var m = res.mesh || {};
		$j('#m_rom_ver').text(res.rom_version || '-');
		$j('#m_local_mac').text(res.local_mac || '-');
		$j('#m_bh_ssid').text(res.backhaul_ssid || '-');

		$j('#mesh_role').val(m.role || 'off');
		$j('#mesh_key').val(m.mesh_key || 'VanKhanh2026');
		$j('#mesh_node_name').val(m.node_name || 'MI-R3P-Mesh');
		$j('#mesh_backhaul').val(m.backhaul || 'wired');
		$j('#mesh_master_ip').val(m.master_ip || '192.168.2.1');
		$j('#mesh_rssi').val(m.roaming_rssi || -78);
		$j('#mesh_sync_wifi').prop('checked', m.sync_wifi !== false);
		onRoleChange();

		if (m.role === 'node') {
			$j('#node_link_st').html(res.linked
				? '<span class="vk-badge vk-ok">ĐÃ GHÉP NỐI MÁY CHỦ MESH</span> (Khớp chữ ký ROM ' + escHtml(res.rom_version) + ')'
				: '<span class="vk-badge vk-fail">CHƯA KẾT NỐI</span> <span class="vk-small">' + escHtml(res.last_error || 'Đang tìm Máy chủ Mesh...') + '</span>');
		}

		var peers = res.peers || [];
		var tbody = $j('#tbl_peers tbody');
		tbody.empty();
		if (!peers.length) {
			tbody.append('<tr><td colspan="6" style="text-align:center;color:#777;">Chưa có Cục Mesh nào kết nối (chỉ router chạy đúng bản ROM ' + escHtml(res.rom_version) + ' + cùng Mesh Key mới được phép ghép nối).</td></tr>');
		} else {
			for (var i = 0; i < peers.length; i++) {
				var p = peers[i];
				var st = p.online ? '<span class="vk-badge vk-ok">ONLINE</span>' : '<span class="vk-badge vk-fail">OFFLINE</span>';
				var bh = p.backhaul === 'wireless' ? 'Không dây 5G' : 'Có dây LAN';
				tbody.append('<tr>' +
					'<td><b>' + escHtml(p.name || 'Mesh Node') + '</b><div class="vk-small">' + escHtml(p.mac) + '</div></td>' +
					'<td>' + escHtml(p.ip || '-') + '</td>' +
					'<td><span class="vk-badge vk-info">' + escHtml(p.rom_version || '-') + '</span></td>' +
					'<td>' + bh + '</td>' +
					'<td>' + st + '<div class="vk-small">' + escHtml(p.last_seen || '') + '</div></td>' +
					'<td style="white-space:nowrap;">' +
						'<button type="button" class="btn btn-mini btn-warning" onclick="rebootPeer(\'' + escHtml(p.ip) + '\')">Khởi động lại</button> ' +
						'<button type="button" class="btn btn-mini btn-danger" onclick="removePeer(\'' + escHtml(p.mac) + '\')">Gỡ</button>' +
					'</td>' +
				'</tr>');
			}
		}
	});
}

function saveMesh() {
	var role = $j('#mesh_role').val();
	if (role === 'node' && !confirm('Chuyển sang Cục Mesh sẽ đưa router này về chế độ Bridge/AP (tắt DHCP) để ghép vào Máy chủ Mesh. Bạn có chắc muốn áp dụng?')) {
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
	showToast('Đang lưu và áp dụng cấu hình Mesh độc quyền...', false);
	apiPost(payload, function(res) {
		if (!res || !res.ok) { showToast((res && res.error) ? res.error : 'Lưu cấu hình Mesh thất bại', true); return; }
		showToast('Đã áp dụng cấu hình Mesh! Nếu vừa chuyển sang Cục Mesh, hãy khởi động lại router để nhận IP từ Máy chủ Mesh.', false);
		loadMeshState();
	});
}

function syncAllPeers() {
	showToast('Đang đồng bộ Wi-Fi xuống toàn bộ Cục Mesh...', false);
	apiPost({ action: 'mesh_sync_all' }, function(res) {
		if (!res || !res.ok) { showToast((res && res.error) ? res.error : 'Đồng bộ lỗi', true); return; }
		showToast('Đã đẩy đồng bộ Wi-Fi & Roaming xuống ' + (res.synced || 0) + ' Cục Mesh đang Online!', false);
	});
}

function rebootPeer(ip) {
	if (!confirm('Khởi động lại Cục Mesh ' + ip + '?')) return;
	apiPost({ action: 'mesh_reboot_node', peer_ip: ip }, function(res) {
		if (!res || !res.ok) { showToast((res && res.error) ? res.error : 'Không gửi được lệnh', true); return; }
		showToast('Đã gửi lệnh khởi động lại tới Cục Mesh ' + ip, false);
	});
}

function removePeer(mac) {
	apiPost({ action: 'mesh_remove_node', peer_mac: mac }, function(res) {
		if (!res || !res.ok) return;
		showToast('Đã gỡ Cục Mesh khỏi danh sách.', false);
		loadMeshState();
	});
}

function vkMeshBoot() {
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
	loadMeshState();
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
						<span>Mesh Wi-Fi Độc Quyền (Khóa chữ ký ROM Văn Khánh)</span>
						<a id="vk_expand_btn" href="/vkmesh.asp" target="_top" class="btn btn-mini btn-info" style="display:none;margin-right:8px;">Mở toàn màn hình</a>
					</h2>
					<div class="round_bottom" style="padding: 10px;">
						<div id="vk_toast" class="vk-toast"></div>

						<div class="vk-card">
							<table width="100%">
								<tr>
									<td><b>Chữ ký bản ROM:</b> <span class="vk-badge vk-info" id="m_rom_ver">...</span></td>
									<td><b>MAC thiết bị:</b> <span id="m_local_mac" style="font-family:monospace;">-</span></td>
									<td><b>SSID Backhaul ẩn 5G:</b> <code id="m_bh_ssid">-</code></td>
									<td style="text-align:right;"><button type="button" class="btn btn-mini btn-primary" onclick="loadMeshState()">Làm mới</button></td>
								</tr>
							</table>
							<div class="vk-small" style="margin-top:6px;">
								* <b>Bảo mật khóa cứng theo bản ROM (kiểu Mesh nhà mạng):</b> Chỉ những router chạy đúng cùng bản ROM Văn Khánh (khớp <code>ROM_MAGIC</code> + <code>ROM_VERSION</code> + chữ ký <code>HMAC-SHA256</code> của Mã ghép nối) mới kết nối được vào mạng Mesh. Cục Mesh hãng khác hoặc ROM khác sẽ bị từ chối tuyệt đối.
							</div>
						</div>

						<div class="vk-card">
							<table class="table table-condensed" style="margin-bottom:6px;">
								<tr>
									<th width="34%">Vai trò thiết bị trong hệ thống Mesh</th>
									<td>
										<select id="mesh_role" onchange="onRoleChange()" style="width:240px;margin:0;">
											<option value="off">Tắt Mesh (Chạy Router độc lập)</option>
											<option value="master">Máy chủ Mesh (Router chính — cấp DHCP &amp; VPN/Proxy)</option>
											<option value="node">Cục Mesh phụ (Mesh Node — cầu nối LAN/Wi-Fi 5G)</option>
										</select>
									</td>
								</tr>
								<tr>
									<th>Mã ghép nối (Mesh Key)</th>
									<td>
										<input type="text" id="mesh_key" style="width:225px;margin:0;" placeholder="VD: VanKhanh2026">
										<span class="vk-small">Đặt giống nhau trên Máy chủ và tất cả Cục Mesh</span>
									</td>
								</tr>
								<tr>
									<th>Ngưỡng chuyển vùng Roaming (dBm)</th>
									<td>
										<input type="number" id="mesh_rssi" value="-78" min="-90" max="-50" style="width:80px;margin:0;">
										<span class="vk-small">Khuyên dùng <code>-78</code> (tự chuyển sang cục Mesh gần nhất khi sóng yếu hơn -78 dBm)</span>
									</td>
								</tr>
								<tr>
									<th>Tự đồng bộ Wi-Fi (2.4G &amp; 5G)</th>
									<td>
										<label style="margin:0;"><input type="checkbox" id="mesh_sync_wifi" checked> Đồng bộ tên Wi-Fi &amp; mật khẩu từ Máy chủ xuống tất cả Cục Mesh</label>
									</td>
								</tr>
								<tbody id="row_node_opts" style="display:none;">
									<tr>
										<th>Tên gợi nhớ Cục Mesh này</th>
										<td><input type="text" id="mesh_node_name" style="width:225px;margin:0;" placeholder="VD: Mesh Tang 2"></td>
									</tr>
									<tr>
										<th>Kiểu kết nối về Máy chủ (Backhaul)</th>
										<td>
											<select id="mesh_backhaul" style="width:240px;margin:0;">
												<option value="wired">Mesh Có dây (Cắm dây LAN — tốc độ tối đa)</option>
												<option value="wireless">Mesh Không dây (Kênh ẩn 5GHz mã hóa riêng)</option>
											</select>
										</td>
									</tr>
									<tr>
										<th>Địa chỉ IP Máy chủ Mesh</th>
										<td><input type="text" id="mesh_master_ip" value="192.168.2.1" style="width:160px;margin:0;"></td>
									</tr>
								</tbody>
							</table>
							<button type="button" class="btn btn-small btn-success" onclick="saveMesh()">Lưu &amp; Áp dụng Mesh</button>
							<button type="button" class="btn btn-small btn-info" onclick="syncAllPeers()" style="margin-left:6px;">Đẩy đồng bộ Wi-Fi ngay</button>
						</div>

						<div id="box_node_status" class="vk-card" style="display:none;">
							<b>Trạng thái kết nối tới Máy chủ Mesh:</b> <span id="node_link_st">Đang kiểm tra...</span>
						</div>

						<div id="box_master_peers" style="display:none;">
							<table class="table table-bordered table-striped vk-table" id="tbl_peers">
								<thead>
									<tr>
										<th>Tên Cục Mesh / MAC</th>
										<th>IP Cục Mesh</th>
										<th>Phiên bản ROM</th>
										<th>Kết nối</th>
										<th>Trạng thái</th>
										<th>Thao tác</th>
									</tr>
								</thead>
								<tbody></tbody>
							</table>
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
