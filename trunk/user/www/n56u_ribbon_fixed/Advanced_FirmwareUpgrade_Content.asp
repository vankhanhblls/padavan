<!DOCTYPE html>
<html>
<head>
<title><#Web_Title#> - <#menu5_6_3#></title>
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
<script>
var $j = jQuery.noConflict();

<% login_state_hook(); %>

function initial(){
	show_banner(1);
	show_menu(5,7,4);
	show_footer();

	if (!login_safe()){
		inputCtrl(document.form.file, 0);
		inputCtrl(document.form.button, 0);
		$j('#ota_check_btn, #ota_save_btn, #ota_upgrade_btn, #ota_reinstall_btn, #ota_mode, #ota_interval, #ota_auto_hour, #ota_proxy_fb').prop('disabled', true);
	}

	otaLoadStatus();
}

var otaPollTimer = null;
var otaFlashingStarted = false;

function otaFmtMB(bytes){
	if (!bytes || bytes <= 0) return '0 MB';
	return (bytes / 1048576).toFixed(2) + ' MB';
}

function otaEsc(s){
	return String(s || '').replace(/&/g,'&amp;').replace(/</g,'&lt;').replace(/>/g,'&gt;');
}

function otaToggleAutoRows(){
	var isAuto = ($j('#ota_mode').val() === 'auto');
	$j('#row_ota_interval').toggle(isAuto);
	$j('#row_ota_hour').toggle(isAuto);
}

function otaRender(cfg, st){
	if (cfg) {
		$j('#ota_mode').val(cfg.mode === 'auto' ? 'auto' : 'manual');
		$j('#ota_interval').val(String(cfg.check_interval || 6));
		$j('#ota_auto_hour').val(String(typeof cfg.auto_hour === 'number' ? cfg.auto_hour : -1));
		$j('#ota_proxy_fb').prop('checked', cfg.use_proxy_fallback !== false);
		otaToggleAutoRows();
	}
	if (!st) return;

	if (st.local) {
		var locTxt = (st.local.target || '-') + ' | ' + (st.local.version || '-');
		if (st.local.commit) locTxt += ' (commit ' + st.local.commit + ')';
		if (st.local.build_time) locTxt += ' - ' + st.local.build_time;
		$j('#ota_local_info').text(locTxt);
	}

	var busy = (st.state === 'checking' || st.state === 'downloading' || st.state === 'verifying' || st.state === 'flashing');
	if (login_safe()) {
		$j('#ota_check_btn').prop('disabled', busy);
		$j('#ota_save_btn').prop('disabled', busy);
		$j('#ota_upgrade_btn').prop('disabled', busy);
		$j('#ota_reinstall_btn').prop('disabled', busy);
	}

	var boxClass = 'alert-info';
	if (st.state === 'available') boxClass = 'alert-success';
	else if (st.state === 'error') boxClass = 'alert-error';
	else if (st.state === 'downloading' || st.state === 'verifying' || st.state === 'flashing') boxClass = 'alert-warning';

	var html = '<strong>' + otaEsc(st.message || 'Sẵn sàng kiểm tra cập nhật') + '</strong>';
	if (st.error) {
		html += '<div style="margin-top:4px; color:#b94a48;">Chi tiết: ' + otaEsc(st.error) + '</div>';
	}
	if (st.via) {
		html += '<div style="margin-top:4px;">Đường truyền: <span class="label label-info">' + otaEsc(st.via) + '</span>';
		if (st.last_checked) html += ' &nbsp;|&nbsp; Kiểm tra lúc: ' + otaEsc(st.last_checked);
		html += '</div>';
	} else if (st.last_checked) {
		html += '<div style="margin-top:4px;">Kiểm tra lúc: ' + otaEsc(st.last_checked) + '</div>';
	}
	if (st.remote_version || st.remote_commit) {
		html += '<div style="margin-top:6px;">Bản GitHub mới nhất: <b>' + otaEsc(st.remote_version || '-') + '</b>';
		if (st.remote_commit) html += ' (commit <code>' + otaEsc(st.remote_commit) + '</code>)';
		if (st.remote_size > 0) html += ' &bull; ' + otaFmtMB(st.remote_size);
		if (st.remote_build_time) html += ' &bull; ' + otaEsc(st.remote_build_time);
		html += '</div>';
		if (st.remote_changelog) {
			html += '<div style="margin-top:4px; font-size:12px;">Thay đổi: ' + otaEsc(st.remote_changelog) + '</div>';
		}
	}

	$j('#ota_status_box')
		.removeClass('alert-info alert-success alert-error alert-warning')
		.addClass(boxClass)
		.html(html);

	if (st.state === 'downloading' || st.state === 'verifying' || st.state === 'flashing') {
		var pct = st.percent || 0;
		$j('#ota_progress_wrap').show();
		$j('#ota_progress_bar').css('width', pct + '%');
		var ptxt = pct + '%';
		if (st.state === 'downloading' && st.total_bytes > 0) {
			ptxt += ' (' + otaFmtMB(st.downloaded_bytes) + ' / ' + otaFmtMB(st.total_bytes);
			if (st.speed_kbps > 0) ptxt += ' - ' + st.speed_kbps + ' KB/s';
			ptxt += ')';
		} else if (st.state === 'verifying') {
			ptxt = 'Đang xác thực SHA256 / MD5 / CRC32...';
		} else if (st.state === 'flashing') {
			ptxt = 'Đang nạp Firmware vào Flash...';
		}
		$j('#ota_progress_text').text(ptxt);
	} else {
		$j('#ota_progress_wrap').hide();
	}

	$j('#ota_upgrade_btn').toggle(!!st.update_available && !busy);
	$j('#ota_reinstall_btn').toggle(!st.update_available && !!st.remote_url && !busy && st.state === 'up_to_date');

	if (st.state === 'flashing' && !otaFlashingStarted) {
		otaFlashingStarted = true;
		otaStopPoll();
		disableCheckChangedStatus();
		showUpgradeBar();
	} else if (st.state === 'downloading' || st.state === 'verifying') {
		otaStartPoll();
	} else {
		otaStopPoll();
	}
}

function otaStartPoll(){
	if (otaPollTimer) return;
	otaPollTimer = setInterval(function(){
		otaLoadStatus(true);
	}, 1000);
}

function otaStopPoll(){
	if (otaPollTimer) {
		clearInterval(otaPollTimer);
		otaPollTimer = null;
	}
}

function otaLoadStatus(silent){
	$j.ajax({
		type: 'POST',
		url: '/vkproxy.cgi',
		contentType: 'application/json',
		data: JSON.stringify({action: 'ota_status'}),
		dataType: 'json',
		timeout: 10000,
		success: function(res){
			if (res && res.ok) {
				otaRender(silent ? null : res.config, res.status);
			}
		}
	});
}

function otaCheckNow(){
	$j('#ota_check_btn').prop('disabled', true).val('Đang kiểm tra...');
	$j('#ota_status_box')
		.removeClass('alert-success alert-error alert-warning')
		.addClass('alert-info')
		.html('<strong>Đang kiểm tra bản cập nhật trên GitHub (tự động dùng VPN Proxy nếu WAN không có mạng)...</strong>');
	$j.ajax({
		type: 'POST',
		url: '/vkproxy.cgi',
		contentType: 'application/json',
		data: JSON.stringify({action: 'ota_check'}),
		dataType: 'json',
		timeout: 34000,
		success: function(res){
			$j('#ota_check_btn').val('Kiểm tra cập nhật Online');
			if (res && res.status) {
				otaRender(res.config, res.status);
			} else {
				$j('#ota_check_btn').prop('disabled', false);
				$j('#ota_status_box').removeClass('alert-info').addClass('alert-error').text((res && res.error) ? res.error : 'Không thể kiểm tra cập nhật');
			}
		},
		error: function(){
			$j('#ota_check_btn').prop('disabled', false).val('Kiểm tra cập nhật Online');
			$j('#ota_status_box').removeClass('alert-info').addClass('alert-error').text('Hết thời gian kết nối tới dịch vụ kiểm tra cập nhật.');
		}
	});
}

function otaSaveConfig(){
	var payload = {
		action: 'ota_save',
		ota_mode: $j('#ota_mode').val(),
		ota_check_interval: parseInt($j('#ota_interval').val(), 10) || 6,
		ota_auto_hour: parseInt($j('#ota_auto_hour').val(), 10),
		ota_use_proxy_fallback: $j('#ota_proxy_fb').is(':checked')
	};
	$j('#ota_save_btn').prop('disabled', true).val('Đang lưu...');
	$j.ajax({
		type: 'POST',
		url: '/vkproxy.cgi',
		contentType: 'application/json',
		data: JSON.stringify(payload),
		dataType: 'json',
		timeout: 10000,
		success: function(res){
			$j('#ota_save_btn').prop('disabled', false).val('Lưu chế độ cập nhật');
			if (res && res.ok) {
				$j('#ota_save_hint').text('Đã lưu cài đặt cập nhật!').css('color', '#468847').show();
				setTimeout(function(){ $j('#ota_save_hint').fadeOut(); }, 3000);
			} else {
				alert((res && res.error) ? res.error : 'Lưu cấu hình thất bại');
			}
		},
		error: function(){
			$j('#ota_save_btn').prop('disabled', false).val('Lưu chế độ cập nhật');
			alert('Không kết nối được tới dịch vụ hệ thống');
		}
	});
}

function otaStartUpgrade(force){
	var msg = force
		? 'Bạn có chắc muốn tải và cài đặt lại bản Firmware mới nhất từ GitHub?\nKhông tắt nguồn Router trong quá trình cập nhật!'
		: 'Bạn có chắc muốn tải và nâng cấp lên bản Firmware mới từ GitHub?\nToàn bộ cấu hình sẽ được giữ nguyên. Không tắt nguồn Router trong quá trình nạp!';
	if (!confirm(msg)) return;
	$j.ajax({
		type: 'POST',
		url: '/vkproxy.cgi',
		contentType: 'application/json',
		data: JSON.stringify({action: 'ota_upgrade', ota_force: !!force}),
		dataType: 'json',
		timeout: 15000,
		success: function(res){
			if (res && res.ok) {
				otaRender(null, res.status);
				otaStartPoll();
			} else {
				alert((res && res.error) ? res.error : 'Không thể bắt đầu cập nhật');
			}
		},
		error: function(){
			alert('Lỗi kết nối khi yêu cầu cập nhật Firmware');
		}
	});
}

function fwUpload(){
	if (!document.form.file.value) {
		alert("<#JS_Shareblanktest#>");
		document.form.file.focus();
		return false;
	}
	disableCheckChangedStatus();
	document.form.submit();
}

$j.fn.fileName = function(){
	var $this = $j(this),
	$val = $this.val(),
	valArray = $val.split('\\'),
	newVal = valArray[valArray.length-1],
	$button = $this.siblings('.button');
	if(newVal !== '') {
		newVal = newVal.substring(0,26);
		$button.text(newVal);
	}
};

</script>
<style>
.file {
	display: inline-block;
	width:218px;
	position: relative;
	-moz-border-radius: 4px;
	-webkit-border-radius:4px;
	border-radius: 4px;
	margin-bottom:0px;
	text-align: center;

	background-color: #f5f5f5;
	*background-color: #e6e6e6;
	background-image: -ms-linear-gradient(top, #ffffff, #e6e6e6);
	background-image: -webkit-gradient(linear, 0 0, 0 100%, from(#ffffff), to(#e6e6e6));
	background-image: -webkit-linear-gradient(top, #ffffff, #e6e6e6);
	background-image: -o-linear-gradient(top, #ffffff, #e6e6e6);
	background-image: linear-gradient(top, #ffffff, #e6e6e6);
	background-image: -moz-linear-gradient(top, #ffffff, #e6e6e6);
	border: 1px solid #ddd;
}
/* style text of the upload field and add an attachment icon */
.file .button {
	font-family: "Helvetica Neue", Helvetica, Arial, sans-serif;
	font-size:11px;
	color:#555;
	height:27px;
	line-height:26px;
	display: block;
}
/* hide the real file upload input field */
.file input {
	cursor: pointer;
	height: 100%;
	position: absolute;
	right: 0;
	top: 0;
	filter: alpha(opacity=1);
	-moz-opacity: 0.01;
	font-size: 100px;
}
</style>
</head>

<body onload="initial();">

<div class="wrapper">
    <div id="LoadingBar" class="popup_bg">
        <center>
        <div class="container-fluid" style="margin-top: 150px;">
            <div class="well" style="background-color: #212121; width: 60%;">
                <div class="progress" style="max-width: 450px; text-align: left;">
                    <div class="bar" id="proceeding_img"><span id="proceeding_img_text"></span></div>
                </div>
                <div class="alert alert-danger" style="max-width: 400px;"><#FIRM_ok_desc#></div>
            </div>
        </div>
        </center>

        <table cellpadding="5" cellspacing="0" id="loadingBarBlock" class="loadingBarBlock" style="position: absolute; margin-left: -10000px;" align="center">
            <tr>
                <td height="80">
                    <div class="progress">
                    </div>
                    <div class="alert alert-info"><#FIRM_ok_desc#></div>
                </td>
            </tr>
        </table>

    </div>
    <div id="Loading" class="popup_bg"></div><!--for uniform show, useless but have exist-->

    <div class="container-fluid" style="padding-right: 0px">
        <div class="row-fluid">
            <div class="span3"><center><div id="logo"></div></center></div>
            <div class="span9" >
                <div id="TopBanner"></div>
            </div>
        </div>
    </div>

    <iframe name="hidden_frame" id="hidden_frame" src="" width="0" height="0" frameborder="0"></iframe>

    <form method="post" action="upgrade.cgi" name="form" target="hidden_frame" enctype="multipart/form-data">
    <input type="hidden" name="current_page" value="Advanced_FirmwareUpgrade_Content.asp">
    <input type="hidden" name="next_page" value="">
    <input type="hidden" name="action_mode" value="">

    <div class="container-fluid">
        <div class="row-fluid">
            <div class="span3">
                <!--Sidebar content-->
                <!--=====Beginning of Main Menu=====-->
                <div class="well sidebar-nav side_nav" style="padding: 0px;">
                    <ul id="mainMenu" class="clearfix"></ul>
                    <ul class="clearfix">
                        <li>
                            <div id="subMenu" class="accordion"></div>
                        </li>
                    </ul>
                </div>
            </div>

            <div class="span9">
                <!--Body content-->
                <div class="row-fluid">
                    <div class="span12">
                        <div class="box well grad_colour_dark_blue">
                            <h2 class="box_head round_top"><#menu5_6#> - <#menu5_6_3#></h2>
                            <div class="round_bottom">
                                <div class="row-fluid">
                                    <div id="tabMenu" class="submenuBlock"></div>
                                    <div class="alert alert-info" style="margin: 10px;">
                                        <#FW_desc1#>
                                        <ol>
                                            <li><#FW_desc2#></li>
                                            <li><#FW_desc3#></li>
                                            <li><#FW_desc4#></li>
                                            <li><#FW_desc5#></li>
                                            <li><#FW_desc6#></li>
                                        </ol>
                                    </div>

                                    <table width="100%" cellpadding="4" cellspacing="0" class="table">
                                        <tr>
                                            <th colspan="2" style="background-color: #E3E3E3;">Cập nhật Firmware Online (GitHub)</th>
                                        </tr>
                                        <tr>
                                            <th width="50%">Bản dựng hiện tại:</th>
                                            <td><span id="ota_local_info" style="font-weight: bold;"><% nvram_get_x("", "productid"); %> | <% nvram_get_x("", "firmver_sub"); %></span></td>
                                        </tr>
                                        <tr>
                                            <th>Chế độ cập nhật:</th>
                                            <td>
                                                <select id="ota_mode" class="input" onchange="otaToggleAutoRows();">
                                                    <option value="manual">Cập nhật thủ công (Kiểm tra &amp; bấm cài đặt)</option>
                                                    <option value="auto">Tự động cập nhật khi có bản build mới</option>
                                                </select>
                                            </td>
                                        </tr>
                                        <tr id="row_ota_interval" style="display:none;">
                                            <th>Chu kỳ kiểm tra tự động:</th>
                                            <td>
                                                <select id="ota_interval" class="input">
                                                    <option value="1">Mỗi 1 giờ</option>
                                                    <option value="6" selected="selected">Mỗi 6 giờ (Khuyên dùng)</option>
                                                    <option value="12">Mỗi 12 giờ</option>
                                                    <option value="24">Mỗi 24 giờ</option>
                                                </select>
                                            </td>
                                        </tr>
                                        <tr id="row_ota_hour" style="display:none;">
                                            <th>Thời điểm tự động cài đặt:</th>
                                            <td>
                                                <select id="ota_auto_hour" class="input">
                                                    <option value="-1" selected="selected">Ngay khi phát hiện bản mới</option>
                                                    <option value="0">00:00 (Đêm)</option>
                                                    <option value="2">02:00 (Đêm)</option>
                                                    <option value="3">03:00 (Đêm)</option>
                                                    <option value="4">04:00 (Đêm)</option>
                                                    <option value="5">05:00 (Sáng sớm)</option>
                                                </select>
                                            </td>
                                        </tr>
                                        <tr>
                                            <th>Dự phòng VPN Proxy:</th>
                                            <td>
                                                <label class="checkbox" style="margin-bottom: 0;">
                                                    <input type="checkbox" id="ota_proxy_fb" checked="checked" />
                                                    Tự động dùng VPN Proxy để kiểm tra &amp; tải cập nhật nếu WAN không có mạng
                                                </label>
                                            </td>
                                        </tr>
                                        <tr>
                                            <td colspan="2" style="text-align: center;">
                                                <input type="button" id="ota_check_btn" class="btn btn-info" style="min-width: 190px; margin: 2px;" onclick="otaCheckNow();" value="Kiểm tra cập nhật Online" />
                                                <input type="button" id="ota_save_btn" class="btn btn-success" style="min-width: 170px; margin: 2px;" onclick="otaSaveConfig();" value="Lưu chế độ cập nhật" />
                                                <input type="button" id="ota_upgrade_btn" class="btn btn-primary" style="min-width: 180px; margin: 2px; display: none;" onclick="otaStartUpgrade(false);" value="Tải &amp; Cập nhật ngay" />
                                                <input type="button" id="ota_reinstall_btn" class="btn" style="min-width: 160px; margin: 2px; display: none;" onclick="otaStartUpgrade(true);" value="Cài lại bản mới nhất" />
                                                <div id="ota_save_hint" style="display:none; margin-top:6px; font-weight:bold;"></div>
                                            </td>
                                        </tr>
                                        <tr>
                                            <td colspan="2" style="border-top: 0 none; padding-top: 0;">
                                                <div id="ota_status_box" class="alert alert-info" style="margin-bottom: 6px;">
                                                    Nhấn <b>Kiểm tra cập nhật Online</b> để kiểm tra bản build mới nhất trên GitHub.
                                                </div>
                                                <div id="ota_progress_wrap" style="display:none; margin-top: 6px;">
                                                    <div class="progress progress-striped active" style="margin-bottom: 4px;">
                                                        <div class="bar" id="ota_progress_bar" style="width: 0%;"></div>
                                                    </div>
                                                    <div id="ota_progress_text" style="text-align: center; font-weight: bold; font-size: 12px;"></div>
                                                </div>
                                            </td>
                                        </tr>
                                    </table>

                                    <table width="100%" cellpadding="4" cellspacing="0" class="table">
                                        <tr>
                                            <th colspan="2" style="background-color: #E3E3E3;">Cập nhật thủ công từ tệp máy tính (.trx)</th>
                                        </tr>
                                        <tr>
                                            <th width="50%"><#FW_item1#></th>
                                            <td><input type="text" class="input" value="<% nvram_get_x("", "productid"); %>" readonly="1"></td>
                                        </tr>
                                        <tr>
                                            <th><#FW_item2#></th>
                                            <td><input type="text" name="firmver" class="input" value="<% nvram_get_x("",  "firmver_sub"); %>" readonly="1"></td>
                                        </tr>
                                        <tr>
                                            <th><#FW_item5#></th>
                                            <td>
                                                <input type="file" name="file" size="36" />
                                            </td>
                                        </tr>
                                        <tr>
                                            <td colspan="2">
                                                <center><input type="button" name="button" class="btn btn-primary" style="width: 219px;" onclick="fwUpload();" value="<#CTL_upload#>" /></center>
                                            </td>
                                        </tr>
                                    </table>

                                    <div class="alert alert-info" style="margin-left: 10px; margin-right: 10px;">
                                        <strong><#FW_note#></strong>
                                        <ol>
                                            <li><#FW_n1#></li>
                                            <li><#FW_n2#></li>
                                        </ol>
                                    </div>

                                </div>
                            </div>
                        </div>
                    </div>
                </div>
            </div>
        </div>
    </div>

    </form>

    <div id="footer"></div>
</div>
</body>
</html>
